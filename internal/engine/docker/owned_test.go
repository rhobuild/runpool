// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// TestWhatCannotBeReadHidesNothingElse: whoever cleans goes on with the others, and is
// told of the one that he was not given. A thing that went since the list was made is no
// error, and an engine that is lost is asked no more.
func TestWhatCannotBeReadHidesNothingElse(t *testing.T) {
	ours := engine.Owner{Instance: "mine", Part: engine.PartWork}.Labels()
	for name, c := range map[string]struct {
		status    int
		lost      error
		want, bad []string
	}{
		"it cannot be read":  {http.StatusInternalServerError, nil, []string{"first", "last", "n", "v"}, []string{"broken", "old"}},
		"it went":            {http.StatusNotFound, nil, []string{"first", "last", "n", "v"}, []string{"old"}},
		"the engine is lost": {0, io.ErrUnexpectedEOF, []string{"first"}, []string{"broken"}},
	} {
		s := &stock{
			containers: []container.InspectResponse{aContainer("first", ours, runs), aContainer("broken", ours, runs), aContainer("last", ours, runs)},
			networks:   []network.Network{{ID: "n", Labels: ours}}, // which Docker is taking away, so it has no range
			volumes:    []volume.Volume{{Name: "old", Labels: ours, CreatedAt: "today"}, {Name: "v", Labels: ours}},
		}
		all, err := engineOf(t, func(r *http.Request) (int, any, error) {
			if !strings.HasSuffix(r.URL.Path, "/broken/json") {
				return s.answer(r)
			}
			status, body, _ := said(c.status, "it says no")
			return status, body, c.lost
		}).Owned(t.Context(), engine.Owner{Instance: "mine"})
		var got []string
		for _, one := range all {
			got = append(got, one.ID)
		}
		if !slices.Equal(got, c.want) || err == nil || slices.ContainsFunc([]string{"broken", "old"}, func(one string) bool {
			return strings.Contains(err.Error(), one) != slices.Contains(c.bad, one)
		}) {
			t.Errorf("%s: it lists %q, and says %v; want %q, and a word of %q", name, got, err, c.want, c.bad)
		}
	}
}

// TestNothingElseIsAsked: a container of another runner that hangs, or a list of another
// kind, would take all the time of whoever asks.
func TestNothingElseIsAsked(t *testing.T) {
	theirs := engine.Owner{Instance: "mine", Part: engine.PartGateway, Runner: "another"}
	s := withOne(engine.PartGateway, runs)
	s.containers = append(s.containers, aContainer("theirs", theirs.Labels(), runs))
	var asked []string
	e := engineOf(t, func(r *http.Request) (int, any, error) {
		asked = append(asked, strings.TrimPrefix(r.URL.Path, "/v1.57"))
		return s.answer(r)
	})
	if _, err := e.Owned(t.Context(), engine.Owner{Instance: "mine", Part: engine.PartGateway, Runner: "runner"}); err != nil {
		t.Error(err)
	}
	if want := []string{"/containers/json", "/containers/it/json"}; !slices.Equal(asked, want) {
		t.Errorf("it asked for %q; want %q", asked, want)
	}
}

// TestAnotherOwnersThingStays. The labels are read again, since a volume may have
// gone and come back with the same name.
func TestAnotherOwnersThingStays(t *testing.T) {
	ours := engine.Owner{Instance: "mine", Part: engine.PartWork, Runner: "runner"}
	for name, owner := range map[string]engine.Owner{
		"of another runner":   {Instance: "mine", Part: engine.PartWork, Runner: "another"},
		"of another instance": {Instance: "other", Part: engine.PartWork, Runner: "runner"},
		"of nobody":           {},
	} {
		s := &stock{
			containers: []container.InspectResponse{aContainer("x", owner.Labels(), runs)},
			networks:   []network.Network{{ID: "x", Labels: owner.Labels()}}, volumes: []volume.Volume{{Name: "x", Labels: owner.Labels()}},
		}
		for _, kind := range []engine.ObjectKind{engine.KindContainer, engine.KindNetwork, engine.KindVolume} {
			if err := engineOf(t, s.answer).Remove(t.Context(), engine.Object{Kind: kind, ID: "x", Owner: ours}); !errors.Is(err, engine.ErrForeignResource) {
				t.Errorf("the %s %s gave %v", kind, name, err)
			}
		}
		if len(s.containers)+len(s.networks)+len(s.volumes) != 3 {
			t.Errorf("one %s was removed", name)
		}
	}
}
