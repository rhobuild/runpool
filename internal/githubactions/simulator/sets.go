// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// enterprises begins the address of an enterprise. The simulated one owns
// every organization.
const enterprises = "enterprises/"

// RunnerGroup is a group of an organization or an enterprise, and which
// repositories may use its sets.
type RunnerGroup struct {
	Name string
	// Repositories are those that it admits, as OWNER/NAME. With none it
	// admits all.
	Repositories []string
	// Public admits public repositories too.
	Public bool
}

type group struct {
	RunnerGroup
	id int
}

// defaultGroup is the group that every address has.
const defaultGroup = "Default"

// Group adds a group to an address, or changes the one of that name.
func (g *GitHub) Group(address string, of RunnerGroup) {
	g.mu.Lock()
	defer g.mu.Unlock()
	address = strings.ToLower(address)
	all := g.groupsOf(address)
	for i := range all {
		if strings.EqualFold(all[i].Name, of.Name) {
			all[i].RunnerGroup = of
			return
		}
	}
	g.groups[address] = append(all, group{RunnerGroup: of, id: len(all) + 1})
}

func (g *GitHub) groupsOf(address string) []group {
	if g.groups[address] == nil {
		g.groups[address] = []group{{RunnerGroup: RunnerGroup{Name: defaultGroup}, id: 1}}
	}
	return g.groups[address]
}

func (g *GitHub) findGroup(c *call) answer {
	address, ok := g.tenant(c)
	if !ok {
		return badCredentials()
	}
	var found []any
	for _, x := range g.groupsOf(address) {
		if strings.EqualFold(x.Name, c.URL.Query().Get("groupName")) {
			found = append(found, map[string]any{"id": x.id, "name": x.Name, "isDefaultGroup": x.id == 1})
		}
	}
	return list(found)
}

// scaleSet is a set, its queue, and the last number that it announced.
type scaleSet struct {
	address  string
	id       int
	name     string
	group    int
	labels   []label
	noUpdate bool
	made     time.Time

	session   *session
	announced int
	// polls counts those that have come, and lastMessage the messages.
	polls       int
	lastMessage int
	messages    []message
}

type label struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type runnerSetting struct {
	DisableUpdate bool `json:"disableUpdate"`
}

// setView is what every answer tells of a set.
type setView struct {
	ID        int           `json:"id"`
	Name      string        `json:"name"`
	GroupID   int           `json:"runnerGroupId"`
	GroupName string        `json:"runnerGroupName"`
	Labels    []label       `json:"labels"`
	Setting   runnerSetting `json:"runnerSetting"`
	Made      time.Time     `json:"createdOn"`
}

// groupOf is the group of a set, whose number is its place in the list.
func (g *GitHub) groupOf(s *scaleSet) group { return g.groupsOf(s.address)[s.group-1] }

func (g *GitHub) view(s *scaleSet) setView {
	return setView{s.id, s.name, s.group, g.groupOf(s).Name, s.labels, runnerSetting{s.noUpdate}, s.made}
}

func (g *GitHub) findSets(c *call) answer {
	address, ok := g.tenant(c)
	if !ok {
		return badCredentials()
	}
	var found []setView
	query := c.URL.Query()
	for _, s := range g.sets {
		if s.address == address && strconv.Itoa(s.group) == query.Get("runnerGroupId") &&
			(!query.Has("name") || s.name == query.Get("name")) {
			found = append(found, g.view(s))
		}
	}
	return list(found)
}

// longestName is how many characters the name of a set may have.
const longestName = 64

func (g *GitHub) createSet(c *call) answer {
	address, ok := g.tenant(c)
	if !ok {
		return badCredentials()
	}
	var in setView
	if err := c.read(&in); err != nil {
		return refuse(http.StatusBadRequest, "", "%v", err)
	}
	if utf8.RuneCountInString(in.Name) > longestName {
		return refuse(http.StatusBadRequest, "", "The name of a runner scale set has at most %d characters.", longestName)
	}
	if in.GroupID < 1 || in.GroupID > len(g.groupsOf(address)) {
		return refuse(http.StatusNotFound, "RunnerGroupNotFoundException", "There is no runner group %d.", in.GroupID)
	}
	for _, s := range g.sets {
		if s.address == address && s.group == in.GroupID && s.name == in.Name {
			return refuse(http.StatusBadRequest, "RunnerScaleSetExistsException",
				"The runner scale set %s already exists in runner group %s.", in.Name, g.groupOf(s).Name)
		}
	}
	s := &scaleSet{address: address, id: g.count(address).set + 1, name: in.Name, group: in.GroupID,
		noUpdate: in.Setting.DisableUpdate, made: time.Now(), lastMessage: firstMessage - 1}
	g.count(address).set++
	if len(in.Labels) == 0 || g.behavior.DropsLabels {
		in.Labels = []label{{Name: in.Name}}
	}
	for _, x := range in.Labels {
		s.labels = append(s.labels, label{Type: "system", Name: x.Name})
	}
	g.sets = append(g.sets, s)
	return reply(http.StatusOK, g.view(s))
}

// count is where an address keeps the last numbers that it gave.
func (g *GitHub) count(address string) *numbers {
	if g.numbers[address] == nil {
		g.numbers[address] = &numbers{}
	}
	return g.numbers[address]
}

// withSet finds the set that a call names, at its own address alone.
func (g *GitHub) withSet(c *call, do func(*scaleSet) answer) answer {
	if _, ok := g.tenant(c); !ok {
		return badCredentials()
	}
	if s := g.setOf(c); s != nil {
		return do(s)
	}
	return refuse(http.StatusNotFound, "RunnerScaleSetNotFoundException", "There is no runner scale set %s.", c.PathValue("set"))
}

// readSet tells what a set has too, whatever it announces.
func (g *GitHub) readSet(c *call) answer {
	return g.withSet(c, func(s *scaleSet) answer {
		return reply(http.StatusOK, struct {
			setView
			Statistics statistics `json:"statistics"`
		}{g.view(s), g.statistics(s)})
	})
}

// updateSet changes what the runners may do. Other labels are accepted and
// change nothing, and a set keeps its name and its group here.
func (g *GitHub) updateSet(c *call) answer {
	return g.withSet(c, func(s *scaleSet) answer {
		in := g.view(s)
		in.Labels = nil
		if err := c.read(&in); err != nil {
			return refuse(http.StatusBadRequest, "", "%v", err)
		}
		if in.Name != s.name || in.GroupID != s.group {
			return refuse(http.StatusNotImplemented, "", "the simulator gives a set no other name and no other group")
		}
		s.noUpdate = in.Setting.DisableUpdate
		return reply(http.StatusOK, g.view(s))
	})
}

// deleteSet takes away a set with its queue and its runners. Its jobs go back
// to wait for another.
func (g *GitHub) deleteSet(c *call) answer {
	return g.withSet(c, func(s *scaleSet) answer {
		g.sets = slices.DeleteFunc(g.sets, func(x *scaleSet) bool { return x == s })
		for _, r := range slices.Clone(g.runners) {
			if r.set == s && r.job == nil {
				g.leave(r)
			}
		}
		for _, j := range slices.Clone(g.jobs) {
			if j.set == s && j.state == assigned {
				g.takeBack(j)
			}
		}
		return answer{status: http.StatusNoContent}
	})
}
