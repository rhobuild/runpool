// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build github_observation

package githubactions_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/actions/scaleset"
)

// createLabelledScaleSet creates a scale set with these labels by the client
// itself, whose answer an observation reads as it came.
func createLabelledScaleSet(t *testing.T, c *scaleset.Client, group *scaleset.RunnerGroup, name string, labels ...string) *scaleset.RunnerScaleSet {
	t.Helper()
	spec := &scaleset.RunnerScaleSet{
		Name:          name,
		RunnerGroupID: group.ID,
		RunnerSetting: scaleset.RunnerSetting{DisableUpdate: true},
	}
	for _, label := range labels {
		spec.Labels = append(spec.Labels, scaleset.Label{Name: label})
	}
	return createScaleSet(t, c, spec)
}

// createScaleSet creates the scale set as described, for a test that needs
// one the product does not make: the adapter makes every other. It
// guarantees the deletion, even when the test fails midway.
func createScaleSet(t *testing.T, c *scaleset.Client, spec *scaleset.RunnerScaleSet) *scaleset.RunnerScaleSet {
	t.Helper()
	name := spec.Name
	created, err := c.CreateRunnerScaleSet(testCtx(t), spec)
	if err != nil {
		t.Fatalf("create scale set %q: %v", name, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// Absence is success only for a set this run deleted on purpose.
		// Every other test here leaves its set to this cleanup and never
		// touches it, so a set missing at cleanup is a set something
		// else removed -- which is worth a failure, and would be
		// swallowed by tolerating absence for all of them.
		if err := c.DeleteRunnerScaleSet(ctx, created.ID); err != nil {
			if !deletedEarly(created.ID) || !hasStatus(err, http.StatusNotFound) {
				t.Errorf("cleanup: delete scale set %d: %v", created.ID, err)
			}
		}
	})
	if created.ID == 0 {
		t.Fatal("created scale set has no id")
	}
	return created
}

// deleteNow removes a scale set the moment an observation is complete.
// The removal is recorded so shared cleanup can distinguish it from a
// scale set that disappeared unexpectedly.
func deleteNow(t *testing.T, c *scaleset.Client, set *scaleset.RunnerScaleSet) {
	t.Helper()
	earlyMu.Lock()
	early[set.ID] = true
	earlyMu.Unlock()
	if err := c.DeleteRunnerScaleSet(testCtx(t), set.ID); err != nil {
		t.Errorf("delete scale set %d: %v", set.ID, err)
	}
}

var (
	earlyMu sync.Mutex
	early   = map[int]bool{}
)

func deletedEarly(id int) bool {
	earlyMu.Lock()
	defer earlyMu.Unlock()
	return early[id]
}

// hasStatus reports an answer of GitHub with this status, and not a failure
// to reach it.
func hasStatus(err error, status int) bool {
	e, ok := errors.AsType[*scaleset.RequestResponseError](err)
	return ok && e.Response != nil && e.Response.StatusCode == status
}

// TestObservationCustomLabelsAreReturnedWithoutName records the labels
// returned when the caller supplies the complete custom set.
func TestObservationCustomLabelsAreReturnedWithoutName(t *testing.T) {
	at := against(t).Organization
	c := newClient(t, at)

	group, err := c.GetRunnerGroupByName(testCtx(t), scaleset.DefaultRunnerGroup)
	if err != nil {
		t.Fatalf("resolve Default runner group: %v", err)
	}
	name := uniqueName(t)
	first, second := name+"-a", name+"-b"
	created := createLabelledScaleSet(t, c, group, name, first, second)

	if got, want := labelNames(created), []string{first, second}; !slices.Equal(got, want) {
		t.Errorf("labels = %v; want exactly %v", got, want)
	}
}

// TestObservationScaleSetLabelsAreFixedAtCreation records whether an update
// changes the labels persisted by the service.
func TestObservationScaleSetLabelsAreFixedAtCreation(t *testing.T) {
	at := against(t).Organization
	c := newClient(t, at)

	group, err := c.GetRunnerGroupByName(testCtx(t), scaleset.DefaultRunnerGroup)
	if err != nil {
		t.Fatalf("resolve Default runner group: %v", err)
	}
	name := uniqueName(t)
	created := createLabelledScaleSet(t, c, group, name, name+"-a")

	updated, err := c.UpdateRunnerScaleSet(testCtx(t), created.ID, &scaleset.RunnerScaleSet{
		Labels: []scaleset.Label{{Name: name + "-a"}, {Name: name + "-b"}},
	})
	if err != nil {
		t.Logf("the service refused the label update: %v", err)
	} else if got := labelNames(updated); len(got) != 1 {
		t.Errorf("labels returned by update = %v; want the original label only", got)
	}

	after, err := c.GetRunnerScaleSetByID(testCtx(t), created.ID)
	if err != nil {
		t.Fatalf("re-read scale set %d: %v", created.ID, err)
	}
	if got, want := labelNames(after), []string{name + "-a"}; !slices.Equal(got, want) {
		t.Errorf("persisted labels = %v; want %v", got, want)
	}
}

// TestObservationScaleSetsMayShareALabel records whether the service accepts
// overlapping custom labels within one runner group.
func TestObservationScaleSetsMayShareALabel(t *testing.T) {
	at := against(t).Organization
	c := newClient(t, at)

	group, err := c.GetRunnerGroupByName(testCtx(t), scaleset.DefaultRunnerGroup)
	if err != nil {
		t.Fatalf("resolve Default runner group: %v", err)
	}
	shared := uniqueName(t) + "-shared"
	for _, name := range []string{uniqueName(t), uniqueName(t)} {
		createLabelledScaleSet(t, c, group, name, shared, name)
	}
	t.Logf("two scale sets in %q accepted label %q", scaleset.DefaultRunnerGroup, shared)
}

// TestObservationScaleSetMayClaimSelfHosted records whether the service
// accepts a label used by classic self-hosted runners.
func TestObservationScaleSetMayClaimSelfHosted(t *testing.T) {
	at := against(t).Organization
	c := newClient(t, at)

	group, err := c.GetRunnerGroupByName(testCtx(t), scaleset.DefaultRunnerGroup)
	if err != nil {
		t.Fatalf("resolve Default runner group: %v", err)
	}
	name := uniqueName(t)
	created := createLabelledScaleSet(t, c, group, name, "self-hosted", name)
	deleteNow(t, c, created)

	if got := labelNames(created); !slices.Contains(got, "self-hosted") {
		t.Errorf("labels = %v; want %q", got, "self-hosted")
	}
}

func labelNames(s *scaleset.RunnerScaleSet) []string {
	out := make([]string, 0, len(s.Labels))
	for _, label := range s.Labels {
		out = append(out, label.Name)
	}
	slices.Sort(out)
	return out
}
