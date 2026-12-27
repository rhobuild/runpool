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
	w       *world
	rows    []Row
	made    int // the names that it gave
	runners []Runner
	closed  []Closed
}

// copied is what a copy of the store has that somebody goes back to later.
func (b *book) copied() book {
	return book{rows: slices.Clone(b.rows), made: b.made, runners: slices.Clone(b.runners), closed: b.closed}
}

func (b *book) Sets(context.Context) ([]Row, error) {
	rows := slices.Clone(b.rows)
	for i := range rows {
		rows[i].Credential, rows[i].Unread = "", Trouble{}
	}
	return rows, b.w.fails(call{what: "sets"})
}

func (b *book) Runners(context.Context) ([]Runner, error) {
	return slices.Clone(b.runners), b.w.fails(call{what: "runners"})
}

func (b *book) Add(_ context.Context, w Wanted) (r Row, err error) {
	err = b.w.does(call{what: "add", of: w.Profile}, func() error {
		if !w.known() {
			return fmt.Errorf("a set of %s has no place", w.Profile)
		}
		i := slices.IndexFunc(b.rows, func(r Row) bool { return r.State != Leaving && r.same(w) })
		if i < 0 {
			i = len(b.rows)
			b.made++
			b.rows = append(b.rows, Row{ID: int64(b.made), Wanted: w, State: Unmade,
				Name: labels.Name{Profile: w.Profile, Architecture: w.Architecture, Instance: "b7f3c1d2", Number: int64(b.made)}.String()})
		}
		b.rows[i].Place, b.rows[i].Group = w.Place, w.Group
		r = b.rows[i]
		r.Credential = ""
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

// wrong keeps the first KiB of a text.
func (r *Row) wrong(code, text string) error {
	if code == "" {
		return fmt.Errorf("the set %d has a trouble with no code", r.ID)
	}
	if r.Trouble.Code != code {
		r.Trouble.Since = time.Now()
	}
	r.Trouble.Code, r.Trouble.Text = code, text[:min(len(text), 1<<10)]
	return nil
}

// numbered gives a row the number of its set, which no other one of its place may have.
func (b *book) numbered(r *Row, number int) error {
	has := func(o Row) bool { return o.ID != r.ID && o.Number == number && o.Place.same(r.Place) }
	if number < 1 || slices.ContainsFunc(b.rows, has) {
		return fmt.Errorf("the set %d cannot have the number %d", r.ID, number)
	}
	r.Number = number
	return nil
}

func (b *book) Made(_ context.Context, id int64, number int) error {
	return b.change("made", id, []State{Unmade, Serving, Refused}, func(r *Row) error {
		if r.State != Serving {
			r.State, r.Trouble = Serving, Trouble{}
		}
		return b.numbered(r, number)
	})
}

func (b *book) Refuse(_ context.Context, id int64, code, text string) error {
	return b.change("refuse", id, []State{Unmade, Serving, Refused}, func(r *Row) error {
		r.State = Refused
		return r.wrong(code, text)
	})
}

func (b *book) Otherwise(_ context.Context, id int64, number int, code, text string) error {
	return b.change("otherwise", id, []State{Unmade, Serving, Refused}, func(r *Row) error {
		r.State = Refused
		return errors.Join(b.numbered(r, number), r.wrong(code, text))
	})
}

func (b *book) Trouble(_ context.Context, id int64, code, text string) error {
	return b.change("trouble", id, []State{Unmade, Serving, Leaving}, func(r *Row) error { return r.wrong(code, text) })
}

func (b *book) Mended(_ context.Context, id int64) error {
	return b.change("mended", id, []State{Unmade, Serving, Leaving}, func(r *Row) error { r.Trouble = Trouble{}; return nil })
}

func (b *book) Retire(_ context.Context, id int64) error {
	return b.change("retire", id, []State{Unmade, Serving, Refused}, func(r *Row) error { r.State, r.Trouble = Leaving, Trouble{}; return nil })
}

func (b *book) Delete(_ context.Context, id int64) error {
	stays := func(r Runner) bool { return r.Set == id && (r.Gone.IsZero() || r.Left.IsZero()) }
	if slices.ContainsFunc(b.runners, stays) {
		b.w.Errorf("the row of the set %d ends before its runners", id)
	}
	return b.w.does(call{what: "end", of: fmt.Sprint(id)}, func() error {
		before := len(b.rows)
		b.rows = slices.DeleteFunc(b.rows, func(r Row) bool { return r.ID == id && r.State == Leaving })
		if len(b.rows) == before {
			b.w.Errorf("the set %d ends and did not leave", id)
		}
		return nil
	})
}

func (b *book) Closed(_ context.Context, entries []Closed) error {
	return b.w.does(call{what: "closed"}, func() error {
		if slices.ContainsFunc(entries, func(c Closed) bool { return c.Code == "" }) {
			err := errors.New("an entry is closed with no code")
			b.w.Error(err)
			return err
		}
		b.closed = entries
		return nil
	})
}

func (b *book) Left(_ context.Context, id int64) error {
	return b.w.does(call{what: "left", of: fmt.Sprint(id)}, func() error {
		for i := range b.runners {
			if b.runners[i].ID == id {
				b.runners[i].Left = time.Now()
			}
		}
		return nil
	})
}
