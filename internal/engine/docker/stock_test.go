// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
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
	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// daemon answers the requests of a client with no network between the two. A body
// that is a reader goes as it is, and any other one as JSON.
type daemon func(*http.Request) (status int, body any, err error)

func (d daemon) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body, err := d(r)
	if err != nil {
		return nil, err
	}
	content, ok := body.(io.Reader)
	if !ok {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		content = bytes.NewReader(encoded)
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(content),
		Request:    r,
	}, nil
}

// stock is a Docker that has things. It keeps to the rules of Docker on names and
// labels. What a request leaves out it fills with what serves nobody, as the settings of
// a daemon may.
type stock struct {
	mu         sync.Mutex
	info       map[string]any // what it says of itself
	containers []container.InspectResponse
	networks   []network.Network
	volumes    []volume.Volume

	asked  []container.CreateRequest                // for each container that it made
	closed network.CreateRequest                    // the last network that it made
	warns  []string                                 // of each container
	starts func(started *container.InspectResponse) // before anybody knows
	says   any                                      // the end or the log of a container, or the news
	other  func(in io.Reader, to wire)              // what is behind a connection that it hands over
	code   *int                                     // of the program in a gateway, which runs until it has one
}

func (s *stock) answer(r *http.Request) (int, any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := strings.Split(strings.Trim(r.URL.Path, "/"), "/")[1:] // after the version
	switch kind := path[0]; {
	case kind == "info":
		return http.StatusOK, s.info, nil
	case kind == "version":
		return http.StatusOK, map[string]any{"Version": Floor}, nil
	case kind == "events":
		return http.StatusOK, s.says, nil
	case len(path) == 1 || kind == "containers" && path[1] == "json":
		return http.StatusOK, s.list(kind, r.URL.Query()), nil
	case path[1] == "create":
		return s.make(kind, r)
	case len(path) == 3 && path[2] != "json":
		return s.act(kind, path[1], path[2], r)
	default:
		return s.one(kind, path[1], r.Method == http.MethodDelete)
	}
}

// one gives a thing, or takes it away.
func (s *stock) one(kind, id string, take bool) (int, any, error) {
	var found any
	switch kind {
	case "containers":
		found, s.containers = pick(s.containers, take, func(one container.InspectResponse) bool { return one.ID == id })
	case "networks":
		found, s.networks = pick(s.networks, take, func(one network.Network) bool { return one.ID == id })
	case "volumes":
		found, s.volumes = pick(s.volumes, take, func(one volume.Volume) bool { return one.Name == id })
	case "exec":
		found = container.ExecInspectResponse{Running: s.code == nil, ExitCode: s.code}
	}
	if found == nil {
		return said(http.StatusNotFound, "there is no "+id)
	}
	if take {
		return http.StatusNoContent, nil, nil
	}
	return http.StatusOK, found, nil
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
	var chosen struct{ Label map[string]bool }
	_ = json.Unmarshal([]byte(query.Get("filters")), &chosen) // there may be none
	has := func(labels map[string]string) bool {
		return !slices.ContainsFunc(slices.Collect(maps.Keys(chosen.Label)), func(label string) bool {
			key, value, valued := strings.Cut(label, "=")
			got, ok := labels[key]
			return !ok || valued && got != value
		})
	}
	switch kind {
	case "containers":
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
	}
	var all volume.ListResponse
	for _, one := range s.volumes {
		if has(one.Labels) {
			all.Volumes = append(all.Volumes, one)
		}
	}
	return all
}

func (s *stock) make(kind string, r *http.Request) (int, any, error) {
	switch kind {
	case "containers":
		var asked container.CreateRequest
		if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
			return 0, nil, err
		}
		made := aContainer(fmt.Sprintf("container-%d", len(s.containers)+1), asked.Labels, created)
		made.Name, made.Config = "/"+r.URL.Query().Get("name"), asked.Config
		made.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
			"its own": {NetworkID: string(asked.HostConfig.NetworkMode)},
		}}
		s.containers, s.asked = append(s.containers, made), append(s.asked, asked)
		return http.StatusCreated, container.CreateResponse{ID: made.ID, Warnings: s.warns}, nil
	case "networks":
		var asked network.CreateRequest
		if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
			return 0, nil, err
		}
		if slices.ContainsFunc(s.networks, func(one network.Network) bool { return one.Name == asked.Name }) {
			return said(http.StatusConflict, "a network has that name")
		}
		made := network.Network{
			ID: fmt.Sprintf("%064x", len(s.networks)+1), Name: asked.Name, Driver: asked.Driver, Internal: asked.Internal, Options: asked.Options, Labels: asked.Labels,
			EnableIPv6: asked.EnableIPv6 == nil || *asked.EnableIPv6, IPAM: network.IPAM{Config: subnets("10.0.0.0/24")},
		}
		s.networks, s.closed = append(s.networks, made), asked
		return http.StatusCreated, network.CreateResponse{ID: made.ID}, nil
	}
	var asked volume.CreateRequest
	err := json.NewDecoder(r.Body).Decode(&asked)
	s.volumes = append(s.volumes, volume.Volume{Name: asked.Name, Labels: asked.Labels})
	return http.StatusCreated, volume.Volume{Name: asked.Name}, err
}

// act does with a thing what the end of a path says. A container has its address once
// it runs.
func (s *stock) act(kind, id, does string, r *http.Request) (int, any, error) {
	if kind != "containers" { // it joins a network, or starts a program
		_, err := io.Copy(io.Discard, r.Body)
		if kind == "exec" {
			return http.StatusSwitchingProtocols, nil, err
		}
		return http.StatusOK, nil, err
	}
	at := slices.IndexFunc(s.containers, func(one container.InspectResponse) bool { return one.ID == id })
	if at < 0 {
		return said(http.StatusNotFound, "there is no "+id)
	}
	switch it := s.containers[at]; does {
	case "archive":
		_, err := io.Copy(io.Discard, r.Body)
		return http.StatusOK, nil, err
	case "start":
		state := runs
		it.State = &state
		if it.NetworkSettings != nil {
			it.NetworkSettings.Networks["its own"].IPAddress = netip.MustParseAddr("10.0.0.2")
		}
		if s.starts != nil {
			s.starts(&it)
		}
		s.containers[at] = it
	case "stop":
	case "wait", "logs":
		return http.StatusOK, s.says, nil
	case "attach":
		return http.StatusSwitchingProtocols, nil, nil
	case "exec":
		return http.StatusCreated, container.ExecCreateResponse{ID: "program"}, nil
	default:
		return 0, nil, fmt.Errorf("nobody does %q here", does)
	}
	return http.StatusNoContent, nil, nil
}

func subnets(all ...string) (configs []network.IPAMConfig) {
	for _, one := range all {
		configs = append(configs, network.IPAMConfig{Subnet: netip.MustParsePrefix(one)})
	}
	return configs
}

const (
	began = "2026-12-01T10:00:01Z"
	ended = "2026-12-01T10:05:00Z"
	never = "0001-01-01T00:00:00Z" // as Docker writes what did not happen
)

var (
	created = container.State{StartedAt: never, FinishedAt: never}
	runs    = container.State{Running: true, StartedAt: began, FinishedAt: never}
	over    = container.State{ExitCode: 137, OOMKilled: true, StartedAt: began, FinishedAt: ended}
)

func aContainer(id string, labels map[string]string, state container.State) container.InspectResponse {
	return container.InspectResponse{ID: id, Name: "/the-" + id, Created: began, Config: &container.Config{Labels: labels, OpenStdin: true}, State: &state}
}

// withOne is a stock with one container, which takes a line.
func withOne(part engine.Part, state container.State) *stock {
	labels := engine.Owner{Instance: "mine", Part: part, Runner: "runner"}.Labels()
	return &stock{containers: []container.InspectResponse{aContainer("it", labels, state)}}
}

func anUplink(instance string) network.Network {
	return network.Network{
		ID: "uplink-of-" + instance, Name: "runpool-" + instance + "-uplink", Driver: bridge,
		Options: map[string]string{apart: "false", "of the daemon": "yes"},
		Labels:  engine.Owner{Instance: instance, Part: engine.PartUplink}.Labels(),
		IPAM:    network.IPAM{Config: subnets("fd00::/64", "10.9.0.0/24")},
	}
}

var ofAJob = strings.Repeat("a", 64)

// aNetwork is the closed one that a job of an instance has.
func aNetwork(instance string) network.Network {
	return network.Network{
		ID: ofAJob, Name: "runpool-" + instance, Driver: lone, Internal: true,
		Labels: engine.Owner{Instance: instance, Part: engine.PartNetwork, Runner: "runner"}.Labels(),
		IPAM:   network.IPAM{Config: subnets("10.8.0.0/24")},
	}
}

// engineOf asks this stand-in and nobody else, by the version of the API that the
// floor has. It hands no connection over: see wired.
func engineOf(t *testing.T, d daemon) *Engine {
	t.Helper()
	return &Engine{cli: speaking(t, d, "1.57")}
}

func speaking(t *testing.T, d daemon, version string) *client.Client {
	t.Helper()
	cli, err := client.New(client.WithHTTPClient(&http.Client{Transport: d}), client.WithAPIVersion(version))
	if err != nil {
		t.Fatal(err)
	}
	return cli
}

// said is an answer with an error, as Docker writes one.
func said(status int, text string) (int, any, error) {
	return status, map[string]any{"message": text}, nil
}
