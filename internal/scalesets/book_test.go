// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/labels"
)

// book is a store in memory. It refuses each change that the store of a machine refuses.
type book struct {
	w        *world
	rows     []Row
	made     int // the names that it gave
	runners  []Runner
	unserved []UnservedTarget
}

// copied is what a copy of the store has that somebody goes back to later.
func (b *book) copied() book {
	return book{rows: slices.Clone(b.rows), made: b.made, runners: slices.Clone(b.runners), unserved: b.unserved}
}

func (b *book) ScaleSets(context.Context) ([]Row, error) {
	rows := slices.Clone(b.rows)
	for i := range rows {
		rows[i].Credential, rows[i].CacheVolume, rows[i].AcceptsPublic, rows[i].Unread = "", false, false, ErrorInfo{}
	}
	return rows, b.w.fails(call{what: "scale sets"})
}

func (b *book) Runners(context.Context) ([]Runner, error) {
	return slices.Clone(b.runners), b.w.fails(call{what: "runners"})
}

func (b *book) EnsureScaleSet(_ context.Context, w Wanted) (r Row, err error) {
	err = b.w.does(call{what: "ensure", of: w.Profile}, func() error {
		if !w.known() {
			return fmt.Errorf("a set of %s has no target", w.Profile)
		}
		i := slices.IndexFunc(b.rows, func(r Row) bool { return r.State != Retiring && r.same(w) })
		if i < 0 {
			i = len(b.rows)
			b.made++
			b.rows = append(b.rows, Row{ID: int64(b.made), Wanted: w, State: Creating,
				Name: labels.Name{Profile: w.Profile, Architecture: w.Architecture, Instance: "b7f3c1d2", Number: int64(b.made)}.String()})
		}
		b.rows[i].Target, b.rows[i].RunnerGroup = w.Target, w.RunnerGroup
		r = b.rows[i]
		r.Credential, r.CacheVolume, r.AcceptsPublic = "", false, false
		return nil
	})
	return r, err
}

// change is of one row, which has to be in one of some states.
func (b *book) change(what string, id int64, states []State, do func(r *Row) error) error {
	return b.w.does(call{what: what, of: fmt.Sprint(id)}, func() error {
		i := slices.IndexFunc(b.rows, func(r Row) bool { return r.ID == id })
		if i < 0 || !slices.Contains(states, b.rows[i].State) {
			err := fmt.Errorf("the set %d is in no state for %q", id, what)
			b.w.Error(err)
			return err
		}
		changed := b.rows[i]
		if err := do(&changed); err != nil {
			b.w.Error(err)
			return err
		}
		b.rows[i] = changed
		return nil
	})
}

func (b *book) Kept(message string) string { return message[:min(len(message), 1<<10)] }

func (b *book) wrong(r *Row, code, message string) error {
	if code == "" {
		return fmt.Errorf("the set %d has an error with no code", r.ID)
	}
	if r.ErrorInfo.Code != code {
		r.ErrorInfo.Since = time.Now()
	}
	r.ErrorInfo.Code, r.ErrorInfo.Message = code, b.Kept(message)
	return nil
}

// identified gives a row the id of its set, which no other one of its target may have.
func (b *book) identified(r *Row, githubID int) error {
	has := func(o Row) bool { return o.ID != r.ID && o.GitHubID == githubID && o.Target.same(r.Target) }
	if githubID < 1 || slices.ContainsFunc(b.rows, has) {
		return fmt.Errorf("the set %d cannot have the id %d", r.ID, githubID)
	}
	r.GitHubID = githubID
	return nil
}

func (b *book) MarkScaleSetServing(_ context.Context, id int64, githubID int) error {
	return b.change("serving", id, []State{Creating, Failed}, func(r *Row) error {
		r.State, r.ErrorInfo = Serving, ErrorInfo{}
		return b.identified(r, githubID)
	})
}

func (b *book) FailScaleSet(_ context.Context, id int64, code, message string) error {
	return b.change("fail", id, []State{Creating, Failed}, func(r *Row) error {
		r.State = Failed
		return b.wrong(r, code, message)
	})
}

func (b *book) FailScaleSetMadeOtherwise(_ context.Context, id int64, githubID int, code, message string) error {
	return b.change("made otherwise", id, []State{Creating, Failed}, func(r *Row) error {
		r.State = Failed
		return errors.Join(b.identified(r, githubID), b.wrong(r, code, message))
	})
}

func (b *book) SetScaleSetError(_ context.Context, id int64, code, message string) error {
	return b.change("error", id, []State{Creating, Serving, Retiring}, func(r *Row) error { return b.wrong(r, code, message) })
}

func (b *book) ClearScaleSetError(_ context.Context, id int64) error {
	return b.change("clear", id, []State{Creating, Serving, Retiring}, func(r *Row) error { r.ErrorInfo = ErrorInfo{}; return nil })
}

func (b *book) RetireScaleSet(_ context.Context, id int64) error {
	return b.change("retire", id, []State{Creating, Serving, Failed}, func(r *Row) error { r.State, r.ErrorInfo = Retiring, ErrorInfo{}; return nil })
}

func (b *book) MarkScaleSetRetired(_ context.Context, id int64) error {
	stays := func(r Runner) bool {
		return r.ScaleSetID == id && (r.RemovedAt.IsZero() || r.AbsentAtGitHubSince.IsZero())
	}
	if slices.ContainsFunc(b.runners, stays) {
		b.w.Errorf("the set %d is retired before its runners", id)
	}
	return b.w.does(call{what: "retired", of: fmt.Sprint(id)}, func() error {
		before := len(b.rows)
		b.rows = slices.DeleteFunc(b.rows, func(r Row) bool { return r.ID == id && r.State == Retiring })
		if len(b.rows) == before {
			b.w.Errorf("the set %d is retired and was not retiring", id)
		}
		return nil
	})
}

func (b *book) RecordUnservedTargets(_ context.Context, targets []UnservedTarget) error {
	return b.w.does(call{what: "unserved"}, func() error {
		for i, t := range targets {
			if t.Code == "" || slices.ContainsFunc(targets[:i], t.is) {
				err := fmt.Errorf("the unserved target %+v has no code, or is there twice", t)
				b.w.Error(err)
				return err
			}
		}
		b.unserved = targets
		return nil
	})
}

func (b *book) RecordRunnerAbsent(_ context.Context, id int64) error {
	return b.w.does(call{what: "absent", of: fmt.Sprint(id)}, func() error {
		for i := range b.runners {
			if b.runners[i].ID == id {
				b.runners[i].AbsentAtGitHubSince = time.Now()
			}
		}
		return nil
	})
}
