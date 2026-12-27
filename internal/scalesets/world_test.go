// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

// world is one machine with its store, and a GitHub. Each call to one of the two may fail, or be
// the last one of a controller that is killed.
type world struct {
	*testing.T
	entries []Entry
	places  map[string]*place // of GitHub, by each address that leads to it
	sets    map[int]*set
	last    int // the last number that GitHub gave

	book book
	pool *pool // of the controller that runs
	log  strings.Builder

	calls []call
	// fails gives an error in place of what a call does, and loses one in place of its answer.
	fails, loses func(c call) error
	// killed says at which call the controller ends, and whether that one was still done.
	killed func(n int) (dies, done bool)
	after  func(c call) // each call
	// alters is what GitHub makes of a set that it is asked for.
	alters func(s *Set)
}

type place struct {
	number string
	groups []Group
}

type set struct {
	Set
	place *place
	made  time.Time
}

// call is one question to GitHub, or one change of the book.
type call struct{ what, credential, url, of string }

type kill struct{}

const (
	one, other = "https://github.com/octo-org/one", "https://github.com/octo-org/other"
	org        = "https://github.com/octo-org"
)

func newWorld(t *testing.T, entries ...Entry) *world {
	return &world{
		T: t, entries: entries, sets: map[int]*set{},
		places: map[string]*place{
			one:   {number: "R_1", groups: []Group{{Number: 1, Name: "Default", Default: true}}},
			other: {number: "R_2", groups: []Group{{Number: 1, Name: "Default", Default: true}}},
			org:   {number: "O_1", groups: []Group{{Number: 1, Name: "Default", Default: true}, {Number: 2, Name: "ci"}, {Number: 3, Name: "release"}}},
		},
		fails: func(call) error { return nil }, loses: func(call) error { return nil },
		killed: func(int) (bool, bool) { return false, false }, after: func(call) {}, alters: func(*Set) {},
	}
}

func entry(url, group string, profiles ...Profile) Entry {
	a, err := address.Parse(url)
	if err != nil {
		panic(err)
	}
	return Entry{Address: a, Group: group, Credential: "app", Profiles: profiles}
}

// run has a new controller keep the sets for a time, and says whether it was killed.
func (w *world) run(lasts time.Duration) (died bool) {
	w.Helper()
	w.pool = &pool{w: w, open: map[int64]time.Time{}, zero: map[int64]bool{}}
	holds := map[string]*runners.Hold{}
	k := New(Parts{
		Entries: w.entries, Architecture: labels.X64, Book: &w.book, Pool: w.pool,
		Log: slog.New(slog.NewTextHandler(&w.log, nil)),
		GitHub: func(credential, url string) (GitHub, error) {
			return client{w, credential, url}, w.fails(call{"credential", credential, url, ""})
		},
		Hold: func(credential string) *runners.Hold {
			if holds[credential] == nil {
				holds[credential] = &runners.Hold{}
			}
			return holds[credential]
		},
	})
	w.book.w = w
	ctx, cancel := context.WithTimeout(w.Context(), lasts)
	defer cancel()
	done := make(chan bool)
	go func() {
		defer func() {
			_, killed := recover().(kill)
			done <- killed
		}()
		k.Keep(ctx)
	}()
	died = <-done
	synctest.Wait()
	return died
}

// does is each call: what it does, unless it fails or the controller dies first.
func (w *world) does(c call, do func() error) error {
	w.calls = append(w.calls, c)
	dies, done := w.killed(len(w.calls))
	if dies && !done {
		panic(kill{})
	}
	err := w.fails(c)
	if err == nil {
		if err = do(); err == nil {
			err = w.loses(c)
		}
		w.after(c)
	}
	if dies {
		panic(kill{})
	}
	return err
}

func (w *world) count(what string) (n int) {
	for _, c := range w.calls {
		if c.what == what {
			n++
		}
	}
	return n
}

// atGitHub gives the sets that GitHub has at an address, each by its group and its labels.
func (w *world) atGitHub(url string) []string {
	var all []string
	for _, s := range w.sets {
		if s.place == w.places[url] {
			all = append(all, fmt.Sprintf("%d: %s", s.Group, strings.Join(slices.Sorted(slices.Values(s.Labels)), " ")))
		}
	}
	slices.Sort(all)
	return all
}

// serves says whether a set with a label is at GitHub with an open session.
func (w *world) serves(label string) bool {
	return slices.ContainsFunc(w.book.rows, func(r Row) bool {
		return w.pool.isOpen(r) && slices.Contains(w.sets[r.Number].Labels, label)
	})
}

// is fails the test unless GitHub has these sets at an address, and the store no others.
func (w *world) is(url string, want ...string) {
	w.Helper()
	if got := w.atGitHub(url); !slices.Equal(got, want) {
		w.Errorf("GitHub has %q at %s; want %q", got, url, want)
	}
	for _, r := range w.book.rows {
		if r.State == Serving && w.sets[r.Number] == nil || r.State == Leaving {
			w.Errorf("the store still has %s, which is %s with %+v", r.Name, r.State, r.Trouble)
		}
	}
}

func status(code int) error {
	return &Failure{Status: code, Err: fmt.Errorf("GitHub answered with status %d", code)}
}

func silence() error { return &Failure{Err: errors.New("nobody answers")} }

// client is GitHub as one credential sees one address.
type client struct {
	w               *world
	credential, url string
}

func (c client) does(what, of string, do func(p *place) error) error {
	return c.w.does(call{what, c.credential, c.url, of}, func() error {
		if p := c.w.places[c.url]; p != nil {
			return do(p)
		}
		return status(404)
	})
}

func (c client) Number(context.Context) (number string, err error) {
	err = c.does("number", "", func(p *place) error { number = p.number; return nil })
	return number, err
}

func (c client) Groups(context.Context) (groups []Group, err error) {
	err = c.does("groups", "", func(p *place) error { groups = p.groups; return nil })
	return groups, err
}

func (c client) MakeSet(_ context.Context, group int, name string, words []string) (made Set, err error) {
	err = c.does("make", name, func(p *place) error {
		for _, s := range c.w.sets {
			if s.place == p && s.Group == group && s.Name == name {
				return status(409)
			}
		}
		c.w.last++
		made = Set{Number: c.w.last, Group: group, Name: name, Labels: slices.Clone(words)}
		c.w.alters(&made)
		c.w.sets[made.Number] = &set{made, p, time.Now()}
		return nil
	})
	switch {
	case err != nil:
		return Set{}, err
	case made.Updates || len(made.Labels) != len(words):
		return made, errors.New("GitHub made another set than the one that was asked for")
	}
	return made, nil
}

func (c client) find(what, of string, is func(*set) bool) (got Set, found bool, err error) {
	err = c.does(what, of, func(p *place) error {
		for _, s := range c.w.sets {
			if s.place == p && is(s) {
				got, found = s.Set, true
			}
		}
		return nil
	})
	return got, found && err == nil, err
}

func (c client) SetNamed(_ context.Context, group int, name string) (Set, bool, error) {
	return c.find("by name", name, func(s *set) bool { return s.Group == group && s.Name == name })
}

func (c client) SetByID(_ context.Context, number int) (Set, bool, error) {
	return c.find("by number", fmt.Sprint(number), func(s *set) bool { return s.Number == number })
}

func (c client) DeleteSet(_ context.Context, number int) error {
	return c.does("delete", fmt.Sprint(number), func(*place) error {
		w := c.w
		for _, r := range w.book.rows {
			if r.Number != number || r.State != Leaving {
				continue
			}
			if !w.pool.zero[r.ID] || slices.ContainsFunc(w.book.runners, func(b Runner) bool { return b.Set == r.ID && b.Left.IsZero() }) {
				w.Errorf("%s is deleted before it announced zero and its runners left", r.Name)
			}
		}
		delete(w.sets, number)
		return nil
	})
}

// pool opens the session of a set that GitHub has half a minute after it is told to serve it,
// and that of a new one later.
type pool struct {
	w    *world
	open map[int64]time.Time // since when it is told to serve a set
	zero map[int64]bool      // whose zero GitHub was told
}

func (p *pool) isOpen(r Row) bool {
	since, told := p.open[r.ID]
	s := p.w.sets[r.Number]
	return told && s != nil && time.Since(since) >= 30*time.Second && time.Since(s.made) >= 150*time.Second
}

func (p *pool) Serve(r Row) bool {
	if r.State != Serving || r.Credential == "" {
		p.w.Errorf("the pool is told to serve %+v", r)
	}
	if _, told := p.open[r.ID]; !told {
		p.open[r.ID] = time.Now()
	}
	return p.isOpen(r)
}

func (p *pool) Close(r Row) bool {
	if r.State == Serving && r.Number != 0 {
		replaced := func(o Row) bool {
			return o.ID != r.ID && labels.Fold(o.Profile) == labels.Fold(r.Profile) && p.isOpen(o)
		}
		if p.isOpen(r) && p.w.wants(r.Profile) && !slices.ContainsFunc(p.w.book.rows, replaced) {
			p.w.Errorf("%s leaves, and nothing serves in its place", r.Name)
		}
	}
	delete(p.open, r.ID)
	if r.Credential != "" {
		p.zero[r.ID] = true
	}
	return true
}

func (w *world) wants(profile string) bool {
	return slices.ContainsFunc(w.entries, func(e Entry) bool {
		return slices.ContainsFunc(e.Profiles, func(p Profile) bool { return labels.Fold(p.Name) == labels.Fold(profile) })
	})
}

func (w *world) troubles() map[string]string {
	all := map[string]string{}
	for _, r := range w.book.rows {
		all[r.Place.Number+"/"+r.Group.Name+"/"+r.Profile] = r.Trouble.Code
	}
	for _, c := range w.book.closed {
		all[c.URL+"/"+c.Group] = c.Code
	}
	maps.DeleteFunc(all, func(_, code string) bool { return code == "" })
	return all
}
