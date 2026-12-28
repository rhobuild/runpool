// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

func TestNumbersRepeatBetweenAddresses(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		here, there := w.listen(repository, "linux"), w.listen(owner, "linux")
		if here.set != there.set {
			t.Errorf("the first sets are %d and %d; want one number", here.set, there.set)
		}
		if err := here.client.DeleteScaleSet(w.Context(), here.set); err != nil {
			t.Fatal(err)
		}
		if _, found, err := there.client.ScaleSetByName(w.Context(), "", "linux"); err != nil || !found {
			t.Errorf("the set of the other address is gone too: %t, %v", found, err)
		}
	})
}

// The client asks for the group by a name in lower case, and GitHub writes it
// with a capital.
func TestTheDefaultGroupIsFoundInAnyCase(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		_, all := w.service(owner).ask(http.MethodGet, tenant+"/runtime/runnergroups/?groupName=default", nil)
		groups, _ := all["value"].([]any)
		if len(groups) != 1 {
			t.Fatalf("groups = %v; want one", all)
		}
		if group, _ := groups[0].(map[string]any); group["name"] != "Default" || group["id"] != 1.0 {
			t.Errorf("group = %v; want Default, which is 1", group)
		}
		if _, err := w.client(owner).RunnerGroupID(w.Context(), "none"); err == nil {
			t.Error("a group that does not exist was found")
		}
	})
}

func TestASetWithNoLabelAnswersToItsName(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		_, set := w.service(repository).make(1, "linux")
		all, _ := set["labels"].([]any)
		if len(all) != 1 {
			t.Fatalf("labels = %v; want one", all)
		}
		if l, _ := all[0].(map[string]any); l["name"] != "linux" || l["type"] != "system" {
			t.Errorf("label = %v; want the name, as one of the system", l)
		}
	})
}

func TestLabelsComeBackWithoutTheName(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		_, set := w.service(repository).make(1, "linux", "self-hosted", "small")
		if got, want := labelsOf(set), []string{"self-hosted", "small"}; !slices.Equal(got, want) {
			t.Errorf("labels = %v; want %v", got, want)
		}
	})
}

// An update of the labels is accepted and changes nothing, while the one that
// forbids a runner to update itself is done.
func TestAnUpdateLeavesTheLabels(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		s := w.service(repository)
		s.make(1, "linux", "small")
		status, updated := s.ask(http.MethodPatch, sets+"/1", map[string]any{"name": "linux", "runnerGroupId": 1,
			"labels": []any{map[string]any{"name": "large"}}, "RunnerSetting": map[string]any{"disableUpdate": true}})
		_, read := s.ask(http.MethodGet, sets+"/1", nil)
		for name, set := range map[string]map[string]any{"the answer": updated, "a later look": read} {
			setting, _ := set["runnerSetting"].(map[string]any)
			if status != http.StatusOK || !slices.Equal(labelsOf(set), []string{"small"}) || setting["disableUpdate"] != true {
				t.Errorf("%s: %d %v; want the first label, and the setting changed", name, status, set)
			}
		}
	})
}

// The product adopts by its number a set that lets the runner update itself,
// and forbids it.
func TestTheProductAdoptsASet(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		w.service(repository).make(1, "linux")
		set, err := w.client(repository).EnsureScaleSet(w.Context(), "", "linux", 1, false, nil)
		if err != nil || !set.Adopted || !set.DisableUpdate {
			t.Errorf("set = %+v, %v; want it adopted, and the update forbidden", set, err)
		}
	})
}

func TestNamesAreUniqueInAGroupAndLabelsAreNot(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		w.Group(owner, simulator.RunnerGroup{Name: "Second"})
		s := w.service(owner)
		s.make(1, "one", "shared")
		if status, body := s.make(1, "one", "other"); status != http.StatusBadRequest || body["typeKey"] != "RunnerScaleSetExistsException" {
			t.Errorf("the same name: %d %v; want the refusal of a set that exists", status, body)
		}
		if status, _ := s.make(2, "one"); status != http.StatusOK {
			t.Errorf("the same name in another group: %d; want 200", status)
		}
		if _, found := s.ask(http.MethodGet, sets+"?runnerGroupId=2&name=one", nil); found["count"] != 1.0 {
			t.Errorf("the sets of that name in one group = %v; want one", found)
		}
		if status, _ := s.make(1, "two", "shared"); status != http.StatusOK {
			t.Errorf("the same label: %d; want 200", status)
		}
		if status, _ := s.make(3, "three"); status != http.StatusNotFound {
			t.Errorf("a group that does not exist: %d; want 404", status)
		}
	})
}

func TestALongNameIsRefused(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		s := w.service(repository)
		for name, want := range map[string]int{
			strings.Repeat("a", 64): http.StatusOK,
			strings.Repeat("ñ", 64): http.StatusOK,
			strings.Repeat("a", 65): http.StatusBadRequest,
		} {
			status, _ := s.make(1, name)
			_, found := s.ask(http.MethodGet, sets+"?runnerGroupId=1&name="+name, nil)
			if there := found["count"] == 1.0; status != want || there != (want == http.StatusOK) {
				t.Errorf("a name of %d characters: %d, and the set is there: %t; want %d", utf8.RuneCountInString(name), status, there, want)
			}
		}
	})
}

// A set tells what it was made with and when, and has no place for more, such
// as who made it.
func TestASetTellsNoMore(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		_, set := w.service(repository).make(1, "linux")
		want := []string{"createdOn", "id", "labels", "name", "runnerGroupId", "runnerGroupName", "runnerSetting"}
		if got := slices.Sorted(maps.Keys(set)); !slices.Equal(got, want) {
			t.Errorf("a set tells %v; want %v", got, want)
		}
	})
}

// A set that announces zero hears nothing, and a reading tells it the job that it has. The one
// that waits is in no number.
func TestAReadingTellsWhatASetHas(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		l.poll(1)
		w.Queue(job("linux"))
		l.poll(1)
		w.Queue(job("linux"))
		if m := l.poll(0); m != nil {
			t.Fatalf("message = %+v; want none at zero", m)
		}
		status, set := w.service(repository).ask(http.MethodGet, sets+"/1", nil)
		said, _ := set["statistics"].(map[string]any)
		if status != http.StatusOK || set["name"] != "linux" || said["totalAssignedJobs"] != 1.0 || said["totalAvailableJobs"] != 0.0 {
			t.Errorf("%d, %v; want the set with one job assigned and none on offer", status, set)
		}
	})
}

func TestAServerMayDropTheLabels(t *testing.T) {
	bubble(t, func(b *simulator.Behavior) { b.DropsLabels = true }, func(t *testing.T, w *world) {
		if _, set := w.service(repository).make(1, "linux", "small"); !slices.Equal(labelsOf(set), []string{"linux"}) {
			t.Errorf("labels = %v; want the name alone", labelsOf(set))
		}
	})
}

// A set that is deleted leaves its job to another, and takes its runner along.
// A second deletion finds nothing.
func TestADeletedSetGivesItsJobsBack(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		s := w.service(repository)
		s.make(1, "first", "shared")
		s.make(1, "second", "shared")
		c := w.client(repository)
		first, second := w.open(c, 1), w.open(c, 2)
		run := w.Queue(job("shared"))
		first.poll(1)
		w.pass(time.Minute)
		if _, err := c.GenerateJITConfig(w.Context(), 1, "runner-1", "_work"); err != nil {
			t.Fatal(err)
		}
		if err := c.DeleteScaleSet(w.Context(), 1); err != nil {
			t.Fatal(err)
		}
		if m := second.poll(1); m == nil || len(m.Assigned) != 1 || w.Job(run).Set != "second" {
			t.Errorf("message = %+v, job = %+v; want the job at the second set", m, w.Job(run))
		}
		// The time that the first set had for it is over, and not that of the
		// second.
		w.pass(simulator.Measured().Lapse - time.Minute)
		if got := w.Job(run); got.Returns != 1 {
			t.Errorf("job = %+v; want it back once, for the deletion", got)
		}
		if status, _ := s.ask(http.MethodDelete, sets+"/1", nil); status != http.StatusNotFound {
			t.Errorf("a second deletion: %d; want 404", status)
		}
		if _, found := s.ask(http.MethodGet, tenant+"/distributedtask/pools/0/agents?agentName=runner-1", nil); found["count"] != 0.0 {
			t.Errorf("runners = %v; want none", found)
		}
	})
	// A runner with a job stays until the job ends.
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		run := w.Queue(job("linux"))
		l.poll(1)
		r := l.runner("runner-1")
		w.pass(time.Minute)
		if err := l.client.DeleteScaleSet(w.Context(), l.set); err != nil {
			t.Fatal(err)
		}
		if err := l.client.RemoveRunner(w.Context(), 1); !errors.Is(err, githubactions.ErrJobStillRunning) {
			t.Errorf("the runner of a set that is gone: %v; want its job running still", err)
		}
		w.Finish(run, simulator.Succeeded)
		<-r.Done()
	})
}

// Whoever still polls for a set that was deleted is not told.
func TestADeletedSetHearsNothing(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		if err := l.client.DeleteScaleSet(w.Context(), l.set); err != nil {
			t.Fatal(err)
		}
		run := w.Queue(job("linux"))
		if m := l.poll(1); m != nil || w.Job(run).Set != "" {
			t.Errorf("message = %+v, job = %+v; want an empty answer and a job that waits", m, w.Job(run))
		}
	})
}
