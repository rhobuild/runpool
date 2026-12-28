// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// asked is a set of a repository, as the configuration asks for it, but for what change makes
// of it.
func asked(change func(w *scalesets.Wanted)) scalesets.Wanted {
	w := scalesets.Wanted{
		Target:      scalesets.Target{Server: "github.com", Scope: address.Repository, GitHubID: 41, URL: "https://github.com/acme/app"},
		RunnerGroup: scalesets.RunnerGroup{GitHubID: 1, Name: "Default", Default: true},
		Profile:     "standard", Architecture: labels.X64, Labels: []string{"standard", "gpu", "linux"}, Credential: "first",
	}
	if change != nil {
		change(&w)
	}
	return w
}

func ofEnterprise(w *scalesets.Wanted) {
	w.Target = scalesets.Target{Server: "github.com", Scope: address.Enterprise, EnterpriseSlug: "acme", URL: "https://github.com/enterprises/acme"}
}

// ensured gives the row of a set that is wanted.
func (s *stand) ensured(change func(w *scalesets.Wanted)) scalesets.Row {
	s.Helper()
	row, err := SetBook{s.store.Store}.EnsureScaleSet(s.Context(), asked(change))
	s.must(err)
	return row
}

// sets are the rows that the book gives now.
func (s *stand) sets() []scalesets.Row {
	s.Helper()
	rows, err := SetBook{s.store.Store}.ScaleSets(s.Context())
	s.must(err)
	return rows
}

// TestASetIsFoundWhateverItsNamesAreNow: what is known by its id gets other names at GitHub,
// and nobody writes labels twice in one way. Another set would leave the jobs of the first with
// nobody.
func TestASetIsFoundWhateverItsNamesAreNow(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ first, now func(w *scalesets.Wanted) }{
		"as it was":              {nil, nil},
		"a repository moved":     {nil, func(w *scalesets.Wanted) { w.Target.URL = "https://github.com/another/name" }},
		"a group renamed":        {nil, func(w *scalesets.Wanted) { w.RunnerGroup.Name = "Machines" }},
		"the labels otherwise":   {nil, func(w *scalesets.Wanted) { w.Labels = []string{"LINUX", "gpu", "Standard", "linux"} }},
		"a profile in capitals":  {nil, func(w *scalesets.Wanted) { w.Profile = "STANDARD" }},
		"another credential":     {nil, func(w *scalesets.Wanted) { w.Credential = "second" }},
		"an enterprise":          {ofEnterprise, ofEnterprise},
		"an enterprise as typed": {ofEnterprise, func(w *scalesets.Wanted) { ofEnterprise(w); w.Target.EnterpriseSlug = "ACME" }},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				made, want := s.ensured(tc.first), asked(tc.now)
				if made.ID == 0 || made.Name == "" || made.State != scalesets.Creating || made.GitHubID != 0 || made.ErrorInfo != (scalesets.ErrorInfo{}) {
					s.Errorf("the new set is %+v", made)
				}
				if plan := scalesets.Compare([]scalesets.Wanted{want}, s.sets()); len(plan.Same) != 1 || len(plan.Make)+len(plan.Retire) != 0 {
					s.Errorf("with the rows of the store the plan is %+v; want the set as it is", plan)
				}
				now := s.ensured(tc.now)
				if now.ID != made.ID || now.Name != made.Name || now.Target.URL != want.Target.URL || now.RunnerGroup.Name != want.RunnerGroup.Name {
					s.Errorf("the set is %+v; want that of %+v, with the names of now", now, made)
				}
				rows := s.sets()
				if len(rows) != 1 || rows[0].Target.URL != want.Target.URL || !reflect.DeepEqual(rows[0].Labels, made.Labels) {
					s.Errorf("the store gives %+v; want %+v alone, with its URL of now", rows, made)
				}
			})
		})
	}
}

// TestAnotherSetIsNotTakenForOne: a repository that was made by the name of one that is gone has
// no part of it.
func TestAnotherSetIsNotTakenForOne(t *testing.T) {
	t.Parallel()
	for name, other := range map[string]func(w *scalesets.Wanted){
		"another repository of the name": func(w *scalesets.Wanted) { w.Target.GitHubID = 42 },
		"an organization of the number":  func(w *scalesets.Wanted) { w.Target.Scope = address.Organization },
		"an enterprise":                  ofEnterprise,
		"another server":                 func(w *scalesets.Wanted) { w.Target.Server = "acme.ghe.com" },
		"another group":                  func(w *scalesets.Wanted) { w.RunnerGroup.GitHubID = 2 },
		"another profile":                func(w *scalesets.Wanted) { w.Profile = "large" },
		"another architecture":           func(w *scalesets.Wanted) { w.Architecture = labels.ARM64 },
		"one label less":                 func(w *scalesets.Wanted) { w.Labels = w.Labels[:2] },
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				first := s.ensured(nil)
				if plan := scalesets.Compare([]scalesets.Wanted{asked(other)}, s.sets()); len(plan.Same) != 0 || len(plan.Make) != 1 {
					s.Errorf("with the rows of the store the plan is %+v; want another set", plan)
				}
				second := s.ensured(other)
				if second.ID == first.ID || strings.EqualFold(second.Name, first.Name) {
					s.Errorf("the two sets are %+v and %+v", first, second)
				}
				if rows := s.sets(); !reflect.DeepEqual(rows, []scalesets.Row{first, second}) {
					s.Errorf("the store gives %+v; want %+v and %+v, the oldest first", rows, first, second)
				}
			})
		})
	}
}

// TestASetThatIsRetiredIsNotGiven. One that is wanted again is made beside it, by another name:
// GitHub may still have the first.
func TestASetThatIsRetiredIsNotGiven(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		book, ctx := SetBook{s.store.Store}, s.Context()
		first := s.ensured(nil)
		s.must(book.MarkScaleSetServing(ctx, first.ID, 7))
		s.must(book.RetireScaleSet(ctx, first.ID))
		second := s.ensured(nil)
		if second.ID == first.ID || second.Name == first.Name || second.State != scalesets.Creating {
			s.Errorf("wanted again it is %+v; want another than %+v", second, first)
		}
		if rows := s.sets(); len(rows) != 2 || rows[0].State != scalesets.Retiring || rows[0].GitHubID != 7 {
			s.Errorf("the store gives %+v; want also the one that GitHub has to delete", rows)
		}
		if err := book.MarkScaleSetServing(ctx, second.ID, 7); err == nil {
			s.Error("two sets have one id of GitHub")
		}
		s.must(book.MarkScaleSetRetired(ctx, first.ID))
		s.must(book.MarkScaleSetServing(ctx, second.ID, 7))
		if again := s.ensured(nil); again.ID != second.ID || again.State != scalesets.Serving {
			s.Errorf("once the first is over the set is %+v; want %+v", again, second)
		}
		if rows := s.sets(); len(rows) != 1 || rows[0].ID != second.ID {
			s.Errorf("the store gives %+v; want %+v alone", rows, second)
		}
	})
}

// TestTheErrorOfASetKeepsItsMoment however often it is told and by which call, also in another
// controller. What is said of it is that of now, and another error has a moment of its own.
func TestTheErrorOfASetKeepsItsMoment(t *testing.T) {
	t.Parallel()
	const refused, missing = "credential_refused", "runner_group_missing"
	type say = func(b SetBook, ctx context.Context, id int64, code, message string) error
	otherwise := func(b SetBook, ctx context.Context, id int64, code, message string) error {
		return b.FailScaleSetMadeOtherwise(ctx, id, 7, code, message)
	}
	for name, tc := range map[string]struct {
		first, then say
		state       scalesets.State
		githubID    int
	}{
		"of one that goes on":   {SetBook.SetScaleSetError, SetBook.SetScaleSetError, scalesets.Creating, 0},
		"of one that failed":    {SetBook.FailScaleSet, SetBook.FailScaleSet, scalesets.Failed, 0},
		"of one made otherwise": {otherwise, otherwise, scalesets.Failed, 7},
		"of one that fails now": {SetBook.SetScaleSetError, SetBook.FailScaleSet, scalesets.Failed, 0},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				id := s.ensured(nil).ID
				is := func(code, message string, since time.Time) {
					s.Helper()
					want := scalesets.ErrorInfo{Code: code, Message: message, Since: since.UTC().Truncate(time.Millisecond)}
					if r := s.sets()[0]; r.ErrorInfo != want || r.State != tc.state || r.GitHubID != tc.githubID {
						s.Errorf("the set %d is %s with %+v; want %d and %s with %+v", r.GitHubID, r.State, r.ErrorInfo, tc.githubID, tc.state, want)
					}
				}
				began := time.Now()
				s.must(tc.first(SetBook{s.store.Store}, s.Context(), id, refused, "GitHub answers 401"))
				for range 3 {
					s.pass(time.Hour)
					s.store = s.store.Restart()
					s.must(tc.then(SetBook{s.store.Store}, s.Context(), id, refused, "GitHub answers 403"))
					is(refused, "GitHub answers 403", began)
				}
				s.must(tc.then(SetBook{s.store.Store}, s.Context(), id, missing, "there is no such group"))
				is(missing, "there is no such group", time.Now())
			})
		})
	}
}

// TestAnErrorThatIsOverIsToldNoMore, and one that comes back is a new one.
func TestAnErrorThatIsOverIsToldNoMore(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		book, id := SetBook{s.store.Store}, s.ensured(nil).ID
		s.must(book.SetScaleSetError(s.Context(), id, "github_failing", "GitHub answers 500"))
		s.must(book.ClearScaleSetError(s.Context(), id))
		if r := s.sets()[0]; r.ErrorInfo != (scalesets.ErrorInfo{}) {
			s.Errorf("once it is over the set has %+v", r.ErrorInfo)
		}
		s.pass(time.Minute)
		s.must(book.SetScaleSetError(s.Context(), id, "github_failing", "GitHub answers 500"))
		if r := s.sets()[0]; !r.ErrorInfo.Since.Equal(time.Now().UTC().Truncate(time.Millisecond)) {
			s.Errorf("as it comes back it is there since %s; want now", r.ErrorInfo.Since)
		}
	})
}

// TestNoTargetIsUnservedTwice, in any capitals: which of the two is right nobody could tell. The
// list of before stays then, and each that goes on keeps its moment.
func TestNoTargetIsUnservedTwice(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		book := SetBook{s.store.Store}
		target := func(url, group string) scalesets.UnservedTarget {
			return scalesets.UnservedTarget{URL: url, RunnerGroup: group, ErrorInfo: scalesets.ErrorInfo{Code: "github_failing", Message: "GitHub answers 500"}}
		}
		kept := func() (list []state.UnservedTarget) {
			s.must(s.store.View(s.Context(), func(v *state.View) error {
				host, err := v.Host()
				list = host.UnservedTargets
				return err
			}))
			return list
		}
		const org, group = "https://github.com/acme", "Machines"
		began := time.Now().UTC().Truncate(time.Millisecond)
		s.must(book.RecordUnservedTargets(s.Context(), []scalesets.UnservedTarget{target(org, group), target(org, "Others")}))
		first := kept()
		if len(first) != 2 || first[0].URL != org || first[0].RunnerGroup != group || first[0].Code != "github_failing" || first[0].Message != "GitHub answers 500" || !first[0].Since.Equal(began) {
			s.Errorf("the store has %+v", first)
		}
		s.pass(time.Minute)
		if err := book.RecordUnservedTargets(s.Context(), []scalesets.UnservedTarget{target(org, "New"), target(org, group), target(strings.ToUpper(org), strings.ToUpper(group))}); err == nil {
			s.Error("one target is there twice")
		}
		if now := kept(); !slices.Equal(now, first) {
			s.Errorf("after a list that was refused the store has %+v; want %+v", now, first)
		}
		s.must(book.RecordUnservedTargets(s.Context(), []scalesets.UnservedTarget{target(strings.ToUpper(org), strings.ToUpper(group))}))
		if now := kept(); len(now) != 1 || !now[0].Since.Equal(began) {
			s.Errorf("the store has %+v; want one, since %s", now, began)
		}
		s.must(book.RecordUnservedTargets(s.Context(), nil))
		if now := kept(); len(now) != 0 {
			s.Errorf("once all are served the store has %+v", now)
		}
	})
}

// TestARunnerIsGivenWhileItMayBeThere, on the machine or at GitHub, and its set is retired only
// after that. A probe is one too, though GitHub never has it. GitHub may count the job of a runner
// for longer, and nobody waits for that.
func TestARunnerIsGivenWhileItMayBeThere(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		book, led, ctx := SetBook{s.store.Store}, s.book(), s.Context()
		of := s.ensured(nil)
		s.room++
		adds := func(name string, purpose runners.Purpose) scalesets.Runner {
			r, err := s.write(name, purpose, set{id: of.ID})
			s.must(err)
			s.must(led.MarkRunnerProvisioned(ctx, r.ID))
			return scalesets.Runner{ID: r.ID, ScaleSetID: of.ID}
		}
		one, probe := adds("one", runners.Job), adds("two", runners.Probe)
		s.must(led.MarkRunnerRegistered(ctx, one.ID, 9, time.Now().Add(time.Hour)))
		s.must(book.RetireScaleSet(ctx, of.ID))
		gives := func(what string, want ...scalesets.Runner) {
			s.Helper()
			if got, err := book.Runners(ctx); err != nil || !slices.Equal(got, want) {
				s.Errorf("%s the store gives %+v: %v; want %+v", what, got, err, want)
			}
			if err := book.MarkScaleSetRetired(ctx, of.ID); err == nil != (len(want) == 0) {
				s.Errorf("%s the set is over: %v", what, err)
			}
		}
		gives("at work", one, probe)
		s.pass(time.Minute)
		s.must(led.MarkRunnerFinished(ctx, one.ID, runners.End{}))
		s.must(led.MarkRunnerFinished(ctx, probe.ID, runners.End{}))
		s.must(led.MarkRunnerRemoved(ctx, one.ID))
		now := time.Now().UTC().Truncate(time.Millisecond)
		one.RemovedAt, probe.AbsentAtGitHubSince = now, now
		gives("while GitHub may have the one, and the machine has the other", one, probe)
		s.must(book.RecordRunnerAbsent(ctx, one.ID))
		gives("while the machine has the probe", probe)
		s.must(led.MarkRunnerRemoved(ctx, probe.ID))
		if len(s.rows()) != 1 {
			s.Error("the job of the runner is counted no more, and this shows nothing")
		}
		gives("once both are gone")
	})
}

// TestASetThatTheStoreRefusesIsTold, or the keeper would serve one that has no row.
func TestASetThatTheStoreRefusesIsTold(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		row, err := SetBook{s.store.Store}.EnsureScaleSet(s.Context(), asked(func(w *scalesets.Wanted) { w.RunnerGroup.GitHubID = 0 }))
		if err == nil || len(s.sets()) != 0 {
			s.Errorf("of a group that GitHub never named the store gives %+v: %v", row, err)
		}
	})
}

// TestAStoreThatIsHeldIsTold by each call, with who holds it, and nothing is changed.
func TestAStoreThatIsHeldIsTold(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		book, ctx, id := SetBook{s.store.Store}, s.Context(), s.ensured(nil).ID
		before := s.sets()
		mend := s.store.Break(statetest.Writes, statetest.Never())
		for name, change := range map[string]func() error{
			"ensure":         func() error { _, err := book.EnsureScaleSet(ctx, asked(ofEnterprise)); return err },
			"serving":        func() error { return book.MarkScaleSetServing(ctx, id, 7) },
			"failed":         func() error { return book.FailScaleSet(ctx, id, "scale_set_refused", "") },
			"made otherwise": func() error { return book.FailScaleSetMadeOtherwise(ctx, id, 7, "scale_set_refused", "") },
			"error":          func() error { return book.SetScaleSetError(ctx, id, "github_failing", "") },
			"no error":       func() error { return book.ClearScaleSetError(ctx, id) },
			"retiring":       func() error { return book.RetireScaleSet(ctx, id) },
			"retired":        func() error { return book.MarkScaleSetRetired(ctx, id) },
			"unserved":       func() error { return book.RecordUnservedTargets(ctx, nil) },
			"absent":         func() error { return book.RecordRunnerAbsent(ctx, 1) },
		} {
			if err := change(); err == nil || !strings.Contains(err.Error(), "another program has been writing") {
				s.Errorf("%s: %v; want who holds the store", name, err)
			}
		}
		mend()
		if now := s.sets(); !reflect.DeepEqual(now, before) {
			s.Errorf("the store gives %+v; want %+v", now, before)
		}
		s.store.Break(statetest.Reads, statetest.Never())
		if _, err := book.ScaleSets(ctx); err == nil {
			s.Error("sets that cannot be read are given as none")
		}
		if _, err := book.Runners(ctx); err == nil {
			s.Error("runners that cannot be read are given as none")
		}
	})
}
