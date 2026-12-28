// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"testing"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// roomy makes sets that have announced room and closed their sessions, so that
// a test sees at once which of them gets a job.
func (w *world) roomy(address string, room map[string]int, order ...string) {
	w.Helper()
	c := w.client(address)
	for at, name := range order {
		l := w.open(c, at+1)
		l.poll(room[name])
		if err := l.Close(w.Context()); err != nil {
			w.Fatal(err)
		}
	}
}

func TestASetServesAJobWhoseLabelsItHolds(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		w.service(repository).make(1, "linux", "self-hosted", "Large", "java")
		w.roomy(repository, map[string]int{"linux": 10}, "linux")
		for name, c := range map[string]struct {
			labels []string
			served bool
		}{
			"one of them":             {[]string{"java"}, true},
			"all, in another order":   {[]string{"java", "Large", "self-hosted"}, true},
			"in another case":         {[]string{"LARGE", "Java"}, true},
			"one that it does not":    {[]string{"java", "arm64"}, false},
			"its name, which is none": {[]string{"linux"}, false},
		} {
			run := w.Queue(simulator.Job{Repository: repository, Labels: c.labels})
			if served := w.Job(run).Set == "linux"; served != c.served {
				t.Errorf("%s: served = %t; want %t", name, served, c.served)
			}
		}
	})
}

// A list that no set holds waits for one that does, and nobody is told.
func TestAListThatNoSetHoldsWaits(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		run := w.Queue(simulator.Job{Repository: repository, Labels: []string{"linux", "large"}})
		if m := l.poll(1); m != nil || w.Job(run).Set != "" {
			t.Fatalf("message = %+v, job = %+v; want nobody told", m, w.Job(run))
		}
		s := w.service(repository)
		s.make(1, "large", "linux", "large")
		if m := w.open(l.client, 2).poll(1); m == nil || len(m.Assigned) != 1 {
			t.Errorf("message = %+v; want the job at the set that came to hold its list", m)
		}
	})
}

// Two sets that hold the same label share its jobs, each up to the number that
// it announced, and what is over waits.
func TestTwoSetsShareByTheirRoom(t *testing.T) {
	for _, c := range []struct {
		mostRoomFirst bool
		want          []string
	}{
		{false, []string{"one", "two", "two", "two", ""}},
		{true, []string{"two", "two", "one", "two", ""}},
	} {
		bubble(t, func(b *simulator.Behavior) { b.MostRoomFirst = c.mostRoomFirst }, func(t *testing.T, w *world) {
			s := w.service(repository)
			s.make(1, "one", "shared")
			s.make(1, "two", "shared")
			w.roomy(repository, map[string]int{"one": 1, "two": 3}, "one", "two")
			for i, want := range c.want {
				if got := w.Job(w.Queue(job("shared"))).Set; got != want {
					t.Errorf("mostRoomFirst = %t: job %d went to %q; want %q", c.mostRoomFirst, i, got, want)
				}
			}
		})
	}
}

// A set gets no more than it announced. A lower number takes nothing back, and
// the last one holds while the set has no session.
func TestTheLastNumberIsTheRoom(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		l.poll(2)
		w.Queue(job("linux"))
		if m := l.poll(1); m == nil || m.Statistics.Assigned != 1 {
			t.Fatalf("message = %+v; want one job", m)
		}
		second := w.Queue(job("linux"))
		if m := l.poll(1); m != nil || w.Job(second).Set != "" {
			t.Errorf("message = %+v; want none for a set that is full", m)
		}
		if m := l.poll(2); m == nil || m.Statistics.Assigned != 2 {
			t.Errorf("message = %+v; want two jobs after the raise", m)
		}
		l.poll(1)
		if err := l.Close(w.Context()); err != nil {
			t.Fatal(err)
		}
		if n := w.open(l.client, l.set); n.Assigned() != 2 {
			t.Errorf("assigned = %d after a lower number; want 2 still", n.Assigned())
		}
	})
}

func TestTheNumberStaysWithNoSession(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		l.poll(1)
		if err := l.Close(w.Context()); err != nil {
			t.Fatal(err)
		}
		first, second := w.Queue(job("linux")), w.Queue(job("linux"))
		if w.Job(first).Set != "linux" || w.Job(second).Set != "" {
			t.Errorf("sets = %q and %q; want one job for the number that stayed", w.Job(first).Set, w.Job(second).Set)
		}
	})
}

// A set of a group serves the repositories that the group admits. One at a
// repository serves that one alone.
func TestAGroupAdmitsRepositories(t *testing.T) {
	for name, c := range map[string]struct {
		group  simulator.RunnerGroup
		job    simulator.Job
		served bool
	}{
		"all":                    {simulator.RunnerGroup{}, simulator.Job{Repository: "acme/app"}, true},
		"another organization":   {simulator.RunnerGroup{}, simulator.Job{Repository: "other/app"}, false},
		"one of the list":        {simulator.RunnerGroup{Repositories: []string{"acme/App"}}, simulator.Job{Repository: "acme/app"}, true},
		"one that is not in it":  {simulator.RunnerGroup{Repositories: []string{"acme/web"}}, simulator.Job{Repository: "acme/app"}, false},
		"a public one":           {simulator.RunnerGroup{}, simulator.Job{Repository: "acme/app", Public: true}, false},
		"a public one, admitted": {simulator.RunnerGroup{Public: true}, simulator.Job{Repository: "acme/app", Public: true}, true},
	} {
		bubble(t, nil, func(t *testing.T, w *world) {
			c.group.Name = "Default"
			w.Group(owner, c.group)
			w.service(owner).make(1, "linux")
			w.roomy(owner, map[string]int{"linux": 1}, "linux")
			c.job.Labels = []string{"linux"}
			if served := w.Job(w.Queue(c.job)).Set == "linux"; served != c.served {
				t.Errorf("%s: served = %t; want %t", name, served, c.served)
			}
		})
	}
	bubble(t, nil, func(t *testing.T, w *world) {
		w.service(repository).make(1, "linux")
		w.roomy(repository, map[string]int{"linux": 2}, "linux")
		other := w.Queue(simulator.Job{Repository: "acme/web", Labels: []string{"linux"}})
		own := w.Queue(simulator.Job{Repository: repository, Public: true, Labels: []string{"linux"}})
		if w.Job(other).Set != "" || w.Job(own).Set != "linux" {
			t.Errorf("a set of a repository has %+v and %+v; want its own jobs alone", w.Job(other), w.Job(own))
		}
	})
}

// A job that names a group goes to a set of that group which holds its labels, though
// another one that holds them came first, and no other set gets it.
func TestAJobMayNameAGroup(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		w.Group(owner, simulator.RunnerGroup{Name: "builders"})
		s := w.service(owner)
		s.make(1, "one", "linux", "java")
		s.make(2, "two", "linux")
		w.roomy(owner, map[string]int{"one": 9, "two": 9}, "one", "two")
		for _, c := range []struct{ group, label, want string }{
			{"", "linux", "one"},
			{"builders", "linux", "two"},
			{"Builders", "linux", "two"},
			{"Default", "linux", "one"},
			{"builders", "java", ""},
			{"testers", "linux", ""},
		} {
			run := w.Queue(simulator.Job{Repository: repository, Labels: []string{c.label}, Group: c.group})
			if got := w.Job(run).Set; got != c.want {
				t.Errorf("a job for %s in the group %q went to %q; want %q", c.label, c.group, got, c.want)
			}
		}
	})
}

// A set of an enterprise serves the repositories of each of its organizations,
// and all of them are its own here.
func TestAnEnterpriseServesItsOrganizations(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen("enterprises/holding", "linux")
		for _, repository := range []string{"acme/app", "other/app"} {
			w.Queue(simulator.Job{Repository: repository, Labels: []string{"linux"}})
		}
		if m := l.poll(2); m == nil || len(m.Assigned) != 2 {
			t.Errorf("message = %+v; want the jobs of both organizations", m)
		}
	})
}
