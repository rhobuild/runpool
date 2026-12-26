// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

const itsImage = "registry.example/image@sha256:" + sixtyFour

// program is the one that a stock has in a gateway.
type program struct {
	asked container.ExecCreateRequest
	state container.ExecInspectResponse
}

// aProof is a container with no more than each has to say.
func aProof() engine.Container {
	return engine.Container{
		Name: "proof", Owner: engine.Owner{Instance: "mine", Part: engine.PartProof}, Image: itsImage, Program: []string{"/runpool-tools", "prove"},
		Rights: engine.RightsNone, Limits: engine.Limits{Processors: 500_000_000, Memory: 64 << 20, Processes: 32, Log: 1 << 20, Stop: 2_500_000_000},
	}
}

// withOne is a stock with one container, which takes a line. A proof has no other.
func withOne(t *testing.T, part engine.Part, state container.State) *stock {
	t.Helper()
	it := aContainer("it", engine.Owner{Instance: "mine", Part: part, Runner: "runner"}.Labels())
	it.State, it.Config.OpenStdin = &state, true
	return &stock{t: t, containers: []container.InspectResponse{it}}
}

var (
	created = container.State{StartedAt: never, FinishedAt: never}
	runs    = container.State{Running: true, StartedAt: began, FinishedAt: never}
	over    = container.State{ExitCode: 3, StartedAt: began, FinishedAt: ended}
)

// ends is how its program does, before the connection of it closes.
func (s *stock) ends(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.program.state.Running, s.program.state.ExitCode = false, &code
}

func (s *stock) makeContainer(r *http.Request) (int, any, error) {
	var asked container.CreateRequest
	if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
		return 0, nil, err
	}
	name := r.URL.Query().Get("name")
	if slices.ContainsFunc(s.containers, func(one container.InspectResponse) bool { return one.Name == "/"+name }) {
		return said(http.StatusConflict, "a container has that name")
	}
	made := aContainer(fmt.Sprintf("container-%d", len(s.containers)+1), asked.Labels)
	state := created
	made.Name, made.Config, made.State = "/"+name, asked.Config, &state
	made.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
		"first": {NetworkID: string(asked.HostConfig.NetworkMode)}, "none": nil,
	}}
	s.containers, s.asked = append(s.containers, made), append(s.asked, asked)
	return http.StatusCreated, container.CreateResponse{ID: made.ID, Warnings: s.warns}, nil
}

// act does with a thing what the end of a path says. A container has its addresses
// once it runs.
func (s *stock) act(kind, id, does string, r *http.Request) (int, any, error) {
	if kind == "networks" { // that one is there is not asked, as Docker does not
		var asked network.ConnectRequest
		if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
			return 0, nil, err
		}
		found, _ := s.find("containers", asked.Container, false).(container.InspectResponse)
		found.NetworkSettings.Networks["second"] = &network.EndpointSettings{NetworkID: id}
		return http.StatusOK, nil, nil
	}
	if kind == "exec" && does == "start" {
		_, err := io.Copy(io.Discard, r.Body)
		return http.StatusSwitchingProtocols, nil, err
	}
	at := slices.IndexFunc(s.containers, func(one container.InspectResponse) bool { return one.ID == id })
	if at < 0 {
		return said(http.StatusNotFound, "there is no "+id)
	}
	switch it := s.containers[at]; does {
	case "archive":
		var err error
		s.files, err = io.ReadAll(r.Body)
		return http.StatusOK, nil, err
	case "start":
		*it.State = runs
		for on, address := range map[string]string{"first": "10.0.2.2", "second": "10.9.0.2"} {
			if it.NetworkSettings != nil && it.NetworkSettings.Networks[on] != nil {
				it.NetworkSettings.Networks[on].IPAddress = netip.MustParseAddr(address)
			}
		}
		if s.starts != nil {
			s.starts(&it)
			s.containers[at] = it
		}
	case "stop":
		*it.State = over
	case "wait":
		return http.StatusOK, s.says, nil
	case "logs":
		s.query = r.URL.RawQuery
		return http.StatusOK, s.says, nil
	case "attach":
		return http.StatusSwitchingProtocols, nil, nil
	case "exec":
		s.program.state.Running = true
		return http.StatusCreated, container.ExecCreateResponse{ID: "program"}, json.NewDecoder(r.Body).Decode(&s.program.asked)
	default:
		return 0, nil, fmt.Errorf("nobody does %q here", does)
	}
	return http.StatusNoContent, nil, nil
}
