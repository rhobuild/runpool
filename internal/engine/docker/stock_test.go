// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"
)

// stock is a Docker that has things. It keeps to the rules of Docker on names and
// labels: a network has a name of its own, and who asks for a volume that is there
// is given it, with no word on its labels. What a request leaves out it fills with
// what serves nobody, as the settings of a daemon may.
type stock struct {
	t          *testing.T
	mu         sync.Mutex
	containers []container.InspectResponse
	networks   []network.Network
	volumes    []volume.Volume
	changes    []string                           // each request that asks for one
	refuses    func(r *http.Request) (status int) // zero lets it through
	listed     func(kind string, r *http.Request) // once an answer is ready, before it is given

	driver  string                                   // who makes its cgroups
	logs    string                                   // the kind of log that it keeps by itself
	closed  network.CreateRequest                    // the last network that it made
	asked   []container.CreateRequest                // for each container that it made
	warns   []string                                 // of each one
	starts  func(started *container.InspectResponse) // before anybody knows
	files   []byte                                   // the last tar
	says    any                                      // the end or the log of a container
	query   string                                   // of that log
	other   func(in io.Reader, to wire)              // what is behind a connection that it hands over
	program program
}

func (s *stock) answer(r *http.Request) (int, any, error) {
	_, rest, _ := strings.Cut(strings.Trim(r.URL.Path, "/"), "/") // after the version
	kind, id, _ := strings.Cut(rest, "/")
	id = strings.TrimSuffix(id, "/json")
	if r.Method == http.MethodGet && (id == "" || id == "json") {
		found := s.list(kind, r.URL.Query())
		if s.listed != nil {
			s.listed(kind, r)
		}
		return http.StatusOK, found, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method != http.MethodGet {
		s.changes = append(s.changes, strings.TrimSuffix(r.Method+" "+rest+"?"+r.URL.RawQuery, "?"))
	}
	if s.refuses != nil {
		if status := s.refuses(r); status != 0 {
			return said(status, "it says no")
		}
	}
	if thing, does, ok := strings.Cut(id, "/"); ok {
		return s.act(kind, thing, does, r)
	}
	if r.Method == http.MethodPost {
		return s.make(kind, r)
	}
	found := s.find(kind, id, r.Method == http.MethodDelete)
	switch {
	case found == nil:
		return said(http.StatusNotFound, "there is no "+id)
	case r.Method == http.MethodDelete:
		return http.StatusNoContent, nil, nil
	}
	return http.StatusOK, found, nil
}

func (s *stock) make(kind string, r *http.Request) (int, any, error) {
	switch kind {
	case "containers":
		return s.makeContainer(r)
	case "networks":
		var asked network.CreateRequest
		if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
			return 0, nil, err
		}
		if slices.ContainsFunc(s.networks, func(one network.Network) bool { return one.Name == asked.Name }) {
			return said(http.StatusConflict, "a network has that name")
		}
		number := len(s.networks) + 1
		made := network.Network{
			ID: fmt.Sprintf("%064x", number), Name: asked.Name, Driver: asked.Driver, Internal: asked.Internal, Options: asked.Options, Labels: asked.Labels,
			EnableIPv4: asked.EnableIPv4 != nil && *asked.EnableIPv4, EnableIPv6: asked.EnableIPv6 == nil || *asked.EnableIPv6,
		}
		if made.EnableIPv4 {
			made.IPAM.Config = subnets(fmt.Sprintf("10.0.%d.0/24", number))
		}
		s.networks, s.closed = append(s.networks, made), asked
		return http.StatusCreated, network.CreateResponse{ID: made.ID}, nil
	case "volumes":
		var asked volume.CreateRequest
		if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
			return 0, nil, err
		}
		if s.find(kind, asked.Name, false) == nil {
			s.volumes = append(s.volumes, volume.Volume{Name: asked.Name, Labels: asked.Labels})
		}
		return http.StatusCreated, volume.Volume{Name: asked.Name}, nil
	}
	return 0, nil, fmt.Errorf("nobody makes %s here", kind)
}

func (s *stock) find(kind, id string, take bool) (found any) {
	switch kind {
	case "containers":
		found, s.containers = pick(s.containers, take, func(one container.InspectResponse) bool { return one.ID == id })
	case "networks":
		found, s.networks = pick(s.networks, take, func(one network.Network) bool { return one.ID == id })
	case "volumes":
		found, s.volumes = pick(s.volumes, take, func(one volume.Volume) bool { return one.Name == id })
	case "exec":
		found = s.program.state
	}
	return found
}

func pick[T any](from []T, take bool, is func(T) bool) (found any, left []T) {
	at := slices.IndexFunc(from, is)
	if at < 0 {
		return nil, from
	}
	found = from[at]
	if take {
		from = slices.Delete(slices.Clone(from), at, at+1)
	}
	return found, from
}

func (s *stock) list(kind string, query url.Values) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	chosen := filters(s.t, query)["label"]
	has := func(labels map[string]string) bool {
		return !slices.ContainsFunc(keys(chosen), func(label string) bool {
			key, value, valued := strings.Cut(label, "=")
			got, ok := labels[key]
			return !ok || valued && got != value
		})
	}
	switch kind {
	case "containers":
		if query.Get("all") != "1" {
			s.t.Error("only the containers that run were asked for")
		}
		all := []container.Summary{}
		for _, one := range s.containers {
			if has(one.Config.Labels) {
				all = append(all, container.Summary{ID: one.ID})
			}
		}
		return all
	case "networks":
		all := []network.Summary{}
		for _, one := range s.networks {
			if has(one.Labels) {
				all = append(all, network.Summary{Network: one})
			}
		}
		return all
	case "info":
		return map[string]any{"CgroupDriver": s.driver, "LoggingDriver": s.logs}
	}
	var all volume.ListResponse
	for _, one := range s.volumes {
		if has(one.Labels) {
			all.Volumes = append(all.Volumes, one)
		}
	}
	return all
}

func filters(t *testing.T, query url.Values) (by map[string]map[string]bool) {
	t.Helper()
	if text := query.Get("filters"); text != "" {
		if err := json.Unmarshal([]byte(text), &by); err != nil {
			t.Error(err)
		}
	}
	return by
}

func subnets(all ...string) (configs []network.IPAMConfig) {
	for _, one := range all {
		configs = append(configs, network.IPAMConfig{Subnet: netip.MustParsePrefix(one)})
	}
	return configs
}
