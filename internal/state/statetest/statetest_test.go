// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package statetest

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"modernc.org/sqlite"

	"github.com/rhobuild/runpool/v2/internal/state"
)

var errPlayed = errors.New("a fault of this test")

// limit is what the store gives to each call.
const limit = 5 * time.Second

// says is a change that a test can tell from another.
func says(what string) func(*state.Tx) error {
	return func(tx *state.Tx) error { return tx.RecordDisksError(what) }
}

func update(t *testing.T, s *Store, what string) {
	t.Helper()
	if err := s.Update(t.Context(), says(what)); err != nil {
		t.Fatal(err)
	}
}

// has judges which change a store has.
func has(t *testing.T, s *Store, want string) {
	t.Helper()
	if err := s.View(t.Context(), func(v *state.View) error {
		host, err := v.Host()
		if host.DisksError != want {
			t.Errorf("the store has %q; want %q", host.DisksError, want)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func wants(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("the error is %v; want %v", err, want)
	}
}

func TestALentStoreIsOpenAsTheControllerHasIt(t *testing.T) {
	_, err := state.Open(t.Context(), New(t).dir)
	wants(t, err, state.ErrLocked)
}

func TestTheStoreFails(t *testing.T) {
	look := func(s *Store) error { return s.View(t.Context(), func(*state.View) error { return nil }) }
	for name, body := range map[string]func(t *testing.T, s *Store){
		"some times and then no more": func(t *testing.T, s *Store) {
			s.Break(Writes, Times(2, errPlayed))
			for range 2 {
				wants(t, s.Update(t.Context(), says("refused")), errPlayed)
			}
			update(t, s, "after them")
			has(t, s, "after them")
		},
		"until it is mended": func(t *testing.T, s *Store) {
			mend := s.Break(Reads, Always(errPlayed))
			for range 3 {
				wants(t, look(s), errPlayed)
			}
			mendNext := s.Break(Reads, Always(errPlayed))
			mend()
			wants(t, look(s), errPlayed) // the end of one fault mends no other
			mendNext()
			wants(t, look(s), nil)
		},
		"after some that pass": func(t *testing.T, s *Store) {
			s.Break(Everything, Times(1, errPlayed).After(2))
			update(t, s, "first")
			has(t, s, "first")
			wants(t, s.Update(t.Context(), says("third")), errPlayed)
			has(t, s, "first")
			if all, looks, kept := s.Calls(Everything), s.Calls(Reads), s.Calls(Commits); all != 4 || looks != 2 || kept != 1 {
				t.Errorf("it counted %d calls, %d looks and %d changes that were kept", all, looks, kept)
			}
		},
		"until the next start": func(t *testing.T, s *Store) {
			s.Break(Everything, Always(errPlayed))
			update(t, s.Restart(), "after it")
		},
	} {
		t.Run(name, func(t *testing.T) { body(t, New(t)) })
	}
}

// TestNothingStaysOfAChangeThatFails breaks a change at each of its calls, for a
// caller that tells the error and for one that hides it and goes on.
func TestNothingStaysOfAChangeThatFails(t *testing.T) {
	s := New(t)
	ran, hides := 0, false
	change := func(tx *state.Tx) error {
		ran++
		err := errors.Join(says("half")(tx), says("whole")(tx))
		if hides {
			return nil
		}
		return err
	}
	if err := s.Update(t.Context(), change); err != nil {
		t.Fatal(err)
	}
	statements := s.Calls(Statements)
	if statements != 5 { // the form, and in each part one that asks and one that writes
		t.Fatalf("a change of two parts has %d statements", statements)
	}
	update(t, s, "before")
	breaks := func(call Call, after, runs int) {
		t.Helper()
		for _, hides = range []bool{false, true} {
			ran = 0
			s.Break(call, Times(1, errPlayed).After(after))
			wants(t, s.Update(t.Context(), change), errPlayed)
			if ran != runs {
				t.Errorf("%s %d: the function was called %d times; want %d", call, after, ran, runs)
			}
			has(t, s, "before")
		}
	}
	breaks(Writes, 0, 0)
	breaks(Statements, 0, 0) // the one that asks for the form
	for after := 1; after < statements; after++ {
		breaks(Statements, after, 1)
	}
	breaks(Commits, 0, 1)
	has(t, s.Restart(), "before")
}

// TestWhatComesAfterAFailureIsRefused, as in a store whose disk is full.
func TestWhatComesAfterAFailureIsRefused(t *testing.T) {
	s := New(t)
	s.Break(Statements, Times(1, errPlayed).After(1))
	wants(t, s.Update(t.Context(), func(tx *state.Tx) error {
		wants(t, says("the one that fails")(tx), errPlayed)
		wants(t, says("the next")(tx), sql.ErrTxDone)
		return nil
	}), errPlayed)
}

// TestAChangeIsFoundByTheNextStartAlone, when the disk failed after it had it.
func TestAChangeIsFoundByTheNextStartAlone(t *testing.T) {
	asks := func(s *Store, want error) {
		wants(t, s.Update(t.Context(), func(tx *state.Tx) error { _, err := tx.Host(); return err }), want)
	}
	for name, test := range map[string]struct {
		call Call
		then func(*Store)
		want string
	}{
		"after a kill":                          {Writes, func(*Store) {}, "lost"},
		"after a kill, by the name of its part": {Commits, func(*Store) {}, "lost"},
		"but for one that was kept since":       {Writes, func(s *Store) { update(t, s, "since") }, "since"},
		"also after one that wrote nothing":     {Writes, func(s *Store) { asks(s, nil) }, "lost"},
		"and after one that did so and was lost too": {Writes, func(s *Store) {
			s.Break(Writes, Done(1, errPlayed))
			asks(s, errPlayed)
		}, "lost"},
		"and after a program that ended in order, since its disk may still fail": {Writes, func(s *Store) { s.Close() }, "lost"},
	} {
		t.Run(name, func(t *testing.T) {
			s := New(t)
			update(t, s, "before")
			s.Break(test.call, Done(1, errPlayed))
			wants(t, s.Update(t.Context(), says("lost")), errPlayed)
			has(t, s, "before")
			test.then(s)
			s = s.Restart()
			has(t, s, test.want)
			update(t, s, "after")
			has(t, s.Restart(), "after")
		})
	}
	t.Run("and a look is whole", func(t *testing.T) {
		s, ran := New(t), false
		s.Break(Reads, Done(1, errPlayed))
		wants(t, s.View(t.Context(), func(v *state.View) error {
			ran = true
			_, err := v.Host()
			return err
		}), errPlayed)
		if !ran {
			t.Error("its function was not called")
		}
	})
}

// TestAStoreThatNeverAnswersIsLeft at each of its calls, by the limit of the
// store or by a shorter one of the caller.
func TestAStoreThatNeverAnswersIsLeft(t *testing.T) {
	for _, call := range []Call{Writes, Statements} {
		t.Run(string(call), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := New(t)
				update(t, s, "before")
				for given, want := range map[time.Duration]time.Duration{time.Hour: limit, time.Second: time.Second} {
					ctx, leave := context.WithTimeout(t.Context(), given)
					mend := s.Break(call, Never())
					began := time.Now()
					wants(t, s.Update(ctx, says("late")), context.DeadlineExceeded)
					if waited := time.Since(began); waited != want {
						t.Errorf("it was left after %s; want %s", waited, want)
					}
					mend()
					leave()
				}
				has(t, s, "before")
			})
		})
	}
}

// TestADiskThatHangsHoldsAChange past the limit of the store and that of the caller, and any other
// call behind it. The change is kept once the disk goes on.
func TestADiskThatHangsHoldsAChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := New(t)
		goesOn := s.Break(Commits, Hangs())
		ctx, leave := context.WithTimeout(t.Context(), time.Second)
		defer leave()
		kept := make(chan error, 1)
		go func() { kept <- s.Update(ctx, says("late")) }()
		synctest.Wait()
		wants(t, s.View(t.Context(), func(*state.View) error { return nil }), context.DeadlineExceeded)
		<-time.After(time.Hour)
		select {
		case err := <-kept:
			t.Fatalf("the change ended with %v while its disk hung", err)
		default:
		}
		goesOn()
		wants(t, <-kept, nil)
		has(t, s, "late")
		update(t, s, "after it")
	})
}

// told is a test that hears that it failed, and goes on.
type told struct {
	testing.TB
	said string
}

func (t *told) Helper()                           {}
func (t *told) Fatalf(format string, args ...any) { t.said = fmt.Sprintf(format, args...) }

// TestAFaultThatSQLiteDoesNotHaveIsRefused, and not played as another one.
func TestAFaultThatSQLiteDoesNotHaveIsRefused(t *testing.T) {
	for call, fault := range map[Call]Fault{Statements: Done(1, errPlayed), Rows: Done(1, errPlayed), Commits: Never(), Writes: Hangs()} {
		s, hears := New(t), &told{TB: t}
		s.t = hears
		if s.Break(call, fault); !strings.Contains(hears.said, string(call)) {
			t.Errorf("the test of %s heard %q", call, hears.said)
		}
	}
}

// TestNobodyElseStandsBetween: a struct with no name is taken for a named one
// that has its fields, so one with a capital would let any package make it.
func TestNobodyElseStandsBetween(t *testing.T) {
	between := reflect.TypeOf(state.OpenThrough).In(2)
	for i := range between.NumField() {
		if field := between.Field(i); field.IsExported() {
			t.Errorf("any package can make a %s, by its field %s", between, field.Name)
		}
	}
}

// TestNothingIsLostBetween: database/sql does without what a connection does not
// have, and the store that is lent would then be another than the real one.
func TestNothingIsLostBetween(t *testing.T) {
	real, err := sqlite.NewConnector(filepath.Join(t.TempDir(), "any.db"))
	if err != nil {
		t.Fatal(err)
	}
	methods := func(c driver.Connector) (all []string) {
		conn, err := c.Connect(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		for _, asked := range []reflect.Type{
			reflect.TypeFor[driver.ConnBeginTx](), reflect.TypeFor[driver.ConnPrepareContext](),
			reflect.TypeFor[driver.ExecerContext](), reflect.TypeFor[driver.QueryerContext](),
			reflect.TypeFor[driver.Pinger](), reflect.TypeFor[driver.SessionResetter](),
			reflect.TypeFor[driver.Validator](), reflect.TypeFor[driver.NamedValueChecker](),
		} {
			if reflect.TypeOf(conn).Implements(asked) {
				all = append(all, asked.Name())
			}
		}
		return all
	}
	if got, want := methods(connector{real, &plan{}}), methods(real); !slices.Equal(got, want) {
		t.Errorf("the connection has %s; want %s", strings.Join(got, ", "), strings.Join(want, ", "))
	}
}
