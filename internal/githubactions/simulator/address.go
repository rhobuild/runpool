// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// place is a repository or an organization, with what it keeps under any name.
type place struct {
	number int64
	public bool
}

// renaming is a change of a name, in lower case.
type renaming struct{ from, to string }

// of is an address after the change: its own name may be another one, or that of its owner.
func (r renaming) of(address string) string {
	if rest, ok := strings.CutPrefix(strings.ToLower(address), r.from); ok && (rest == "" || rest[0] == '/') {
		return r.to + rest
	}
	return address
}

// Number is the one that GitHub has for a repository or an organization, by any name that it had.
func (g *GitHub) Number(address string) int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.placeOf(g.now(strings.ToLower(address))).number
}

// Publish lets everybody read a repository, or again only whom it lets in.
func (g *GitHub) Publish(repository string, public bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.placeOf(g.now(strings.ToLower(repository))).public = public
}

// Rename gives a repository or an organization another name. All that it has goes with it, and
// so do the secrets that were given for it. No other one gets a name that was left here.
func (g *GitHub) Rename(from, to string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := renaming{strings.ToLower(from), strings.ToLower(to)}
	if g.places[r.to] != nil || g.now(r.to) != r.to {
		panic("simulator: another one has or had the name " + to)
	}
	g.renamed = append(g.renamed, r)
	g.places, g.groups, g.numbers = under(r, g.places), under(r, g.groups), under(r, g.numbers)
	for _, all := range g.groups {
		for i := range all {
			all[i].Repositories = slices.Clone(all[i].Repositories)
			for n, repository := range all[i].Repositories {
				all[i].Repositories[n] = r.of(repository)
			}
		}
	}
	for _, s := range g.sets {
		s.address = r.of(s.address)
	}
	for _, j := range g.jobs {
		j.Repository = r.of(j.Repository)
	}
	for secret, k := range g.grants {
		k.address = r.of(k.address)
		g.grants[secret] = k
	}
	for installation, app := range g.apps {
		app.Account = r.of(app.Account)
		g.apps[installation] = app
	}
}

// under is what each address has, by its name after a change.
func under[T any](r renaming, all map[string]T) map[string]T {
	renamed := map[string]T{}
	for address, has := range all {
		renamed[r.of(address)] = has
	}
	return renamed
}

// now is the last name of an address, whichever of its names it is asked for by.
func (g *GitHub) now(address string) string {
	for _, r := range g.renamed {
		address = r.of(address)
	}
	return address
}

func (g *GitHub) placeOf(address string) *place {
	if g.places[address] == nil {
		g.places[address] = &place{number: g.next()}
	}
	return g.places[address]
}

// permitted answers a call to the REST API about an address, for a person or for an App that
// is installed there. A former name of a repository sends the call on to its number. One of an
// organization is not there, and neither are its repositories by that name.
func (g *GitHub) permitted(c *call, do func(address string) answer) answer {
	k, installed := g.presented(c, "Bearer", forInstallation)
	if !installed && c.Header.Get("Authorization") != "Bearer "+Token {
		return badCredentials()
	}
	asked, known := g.named(c)
	address := g.now(asked)
	owner, _, _ := strings.Cut(asked, "/")
	switch {
	case !known || g.now(owner) != owner:
		return refuse(http.StatusNotFound, "", "Not Found")
	case installed && address != k.address && !strings.HasPrefix(address, k.address+"/"):
		return refuse(http.StatusForbidden, "", "Resource not accessible by integration")
	case address != asked:
		return g.sentOn(c, address)
	}
	return do(address)
}

// named is the address in the path of a call, in lower case, or that of the number there.
func (g *GitHub) named(c *call) (address string, known bool) {
	if number := c.PathValue("number"); number != "" {
		for address, p := range g.places {
			if strconv.FormatInt(p.number, 10) == number {
				return address, true
			}
		}
		return "", false
	}
	address = c.PathValue("owner")
	if repository := c.PathValue("repository"); repository != "" {
		address += "/" + repository
	}
	if enterprise := c.PathValue("enterprise"); enterprise != "" {
		address = enterprises + enterprise
	}
	return strings.ToLower(address), true
}

func (g *GitHub) sentOn(c *call, address string) answer {
	to := *c.URL
	to.Scheme, to.Host = "https", c.Host
	to.Path = strings.Replace(to.Path, "/repos/"+c.PathValue("owner")+"/"+c.PathValue("repository"),
		"/repositories/"+strconv.FormatInt(g.placeOf(address).number, 10), 1)
	status := http.StatusMovedPermanently
	if c.Method != http.MethodGet {
		status = http.StatusTemporaryRedirect
	}
	a := refuse(status, "", "Moved Permanently")
	a.to = to.String()
	return a
}

func (g *GitHub) readAddress(c *call) answer {
	return g.permitted(c, func(address string) answer {
		if strings.Contains(address, "/") {
			return reply(http.StatusOK, g.repository(address))
		}
		return reply(http.StatusOK, map[string]any{"id": g.placeOf(address).number, "login": address})
	})
}

func (g *GitHub) repository(address string) map[string]any {
	p := g.placeOf(address)
	return map[string]any{"id": p.number, "full_name": address, "private": !p.public}
}

func (g *GitHub) listGroups(c *call) answer {
	return g.permitted(c, func(address string) answer {
		all := []any{}
		for _, x := range g.groupsOf(address) {
			open := "all"
			if len(x.Repositories) > 0 {
				open = "selected"
			}
			all = append(all, map[string]any{"id": x.id, "name": x.Name, "default": x.id == 1,
				"visibility": open, "allows_public_repositories": x.Public})
		}
		return page(c, "runner_groups", all)
	})
}

// listAdmitted has nothing for a group that is open to all.
func (g *GitHub) listAdmitted(c *call) answer {
	return g.permitted(c, func(address string) answer {
		for _, x := range g.groupsOf(address) {
			if strconv.Itoa(x.id) != c.PathValue("group") {
				continue
			}
			all := []any{}
			for _, repository := range x.Repositories {
				all = append(all, g.repository(strings.ToLower(repository)))
			}
			return page(c, "repositories", all)
		}
		return refuse(http.StatusNotFound, "", "Not Found")
	})
}

// apart is between the two numbers of a runner, the one of this list and the one of the
// Actions service. Whoever takes one for the other then fails here.
const apart = 1000

func (g *GitHub) listRunners(c *call) answer {
	return g.permitted(c, func(address string) answer {
		all := []any{}
		for _, r := range g.runners {
			if r.set.address != address {
				continue
			}
			status := "offline"
			if r.state == idle || r.state == busy {
				status = "online"
			}
			all = append(all, map[string]any{"id": r.id + apart, "name": r.name, "status": status, "busy": r.job != nil})
		}
		return page(c, "runners", all)
	})
}

// page answers with the part of a list that a call asks for, as the REST API gives one.
func page(c *call, name string, all []any) answer {
	size, number := 30, 1
	if n, err := strconv.Atoi(c.URL.Query().Get("per_page")); err == nil && n > 0 {
		size = min(n, 100)
	}
	if n, err := strconv.Atoi(c.URL.Query().Get("page")); err == nil && n > 0 {
		number = n
	}
	begin := min((number-1)*size, len(all))
	return reply(http.StatusOK, map[string]any{"total_count": len(all), name: all[begin:min(begin+size, len(all))]})
}
