// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"testing"
	"time"
)

const aMonth = 30 * 24 * time.Hour

// goesBy ends the history by its age, whole and in one change, since it is short
// here.
func goesBy(age time.Duration) func(*Tx) error {
	return func(tx *Tx) error {
		for {
			if more, err := tx.Forget(age); err != nil || !more {
				return err
			}
		}
	}
}

// remembered gives the runners that a store has, those that are over among them.
func remembered(t *testing.T, s *Store) (names []string) {
	t.Helper()
	rows, err := s.db.Query("SELECT name FROM runners ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return names
}

// TestARunnerIsForgottenAtItsAge, which begins when it is gone, whatever came
// after that.
func TestARunnerIsForgottenAtItsAge(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		update(t.T, s, inOrder(works("first", 1), ends(1, End{}), goes(1), works("second", 2), ends(2, End{})))
		t.pass(time.Hour)
		update(t.T, s, inOrder(goes(2), leaves(1), leaves(2), completes("first", Job{}), completes("second", Job{})))
		t.pass(aMonth - time.Hour - time.Millisecond)
		update(t.T, s, goesBy(aMonth))
		same(t.T, "a moment before", remembered(t.T, s), []string{"first", "second"})
		t.pass(time.Millisecond)
		update(t.T, s, goesBy(aMonth))
		same(t.T, "at the age of the first", remembered(t.T, s), []string{"second"})
		t.pass(time.Hour)
		update(t.T, s, goesBy(aMonth))
		same(t.T, "at the age of the second", remembered(t.T, s), nil)
	})
}

// TestNoHistoryStillCounts: with an age of zero nothing is kept of a runner that
// is over, and all of one that is not, however long ago it began.
func TestNoHistoryStillCounts(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		update(t.T, s, inOrder(
			works("over", 1), ends(1, End{}), completes("over", Job{}), leaves(1), goes(1),
			works("not settled", 2), ends(2, End{}), leaves(2), goes(2),
			works("at GitHub", 3), ends(3, End{}), completes("at GitHub", Job{}), goes(3),
			works("not gone", 4), ends(4, End{}), completes("not gone", Job{}), leaves(4),
			works("at work", 5),
			starts(forProof("a proof")), ends(6, End{}), goes(6)))
		stay := []string{"not settled", "at GitHub", "not gone", "at work"}
		update(t.T, s, goesBy(0))
		same(t.T, "in the moment of its end", remembered(t.T, s), stay)
		t.pass(12 * aMonth)
		before := runners(t.T, s)
		update(t.T, s, goesBy(0))
		same(t.T, "after a year", remembered(t.T, s), stay)
		same(t.T, "what is known of those that stay", runners(t.T, s), before)
		update(t.T, s, inOrder(settles(1, now()), leaves(3), goes(4), goesBy(0)))
		same(t.T, "once each has what it lacked", remembered(t.T, s), []string{"at work"})
	})
}

// TestALateWordReachesNoOtherRunner: whoever watched a runner may speak of it once
// more after it is forgotten, and a new one is there by then.
func TestALateWordReachesNoOtherRunner(t *testing.T) {
	dir := t.TempDir()
	s := enter(t, Open, dir)
	update(t, s, inOrder(adds(wanted), made(7), works("first", 1), ends(1, End{}), completes("first", Job{}), goes(1), leaves(1), goesBy(0)))
	same(t, "the first is over", remembered(t, s), nil)
	closed(t, s)
	s = enter(t, Open, dir)
	for i, state := range []RunnerState{RunnerCreating, RunnerReady, RunnerOrdered, RunnerEnded, RunnerGone} {
		steps := []func(int64) func(*Tx) error{readies, orders, endsBy(End{}), goes}[:i]
		update(t, s, func(tx *Tx) error { return lives(tx, forJob(string(state)), steps...) })
	}
	before := runners(t, s)
	if len(before) != 5 {
		t.Fatalf("there are %d runners; want one in each state", len(before))
	}
	for name, word := range map[string]func(*Tx) error{
		"ready": readies(1), "ordered": orders(1), "busy": says(1), "ended": ends(1, End{}), "gone": goes(1), "left": leaves(1),
		"gateway failed": func(tx *Tx) error { return tx.GatewayFailed(1, "no answer") },
		"gateway mended": func(tx *Tx) error { return tx.GatewayMended(1) },
		"job started":    func(tx *Tx) error { return tx.JobStarted("first", Job{}) },
		"job completed":  completes("first", Job{}),
	} {
		update(t, s, func(tx *Tx) error { // the change goes on
			if err := word(tx); !errors.Is(err, ErrNotFound) {
				t.Errorf("%s, of one that was forgotten: %v; want %v", name, err, ErrNotFound)
			}
			return nil
		})
	}
	same(t, "the runners that are there", runners(t, s), before)
}

// TestALongHistoryEndsInParts, so that no change of it reaches its limit.
func TestALongHistoryEndsInParts(t *testing.T) {
	s := serving(t)
	if _, err := s.db.Exec(`WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 2500)
		INSERT INTO runners (name, purpose, scale_set, profile, image, cpu, memory, swap, state, created_at, gone_at, settled_at, left_at)
		SELECT 'runner ' || i, 'job', 1, 'standard', 'sha256:1', 1, 1, 0, 'gone', 1, 1, 1, 1 FROM n`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		more bool
		stay int
	}{{true, 1500}, {true, 500}, {false, 0}, {false, 0}} {
		update(t, s, func(tx *Tx) error {
			more, err := tx.Forget(time.Hour)
			if more != want.more {
				t.Errorf("there are more: %v; want %v", more, want.more)
			}
			return err
		})
		if have := len(remembered(t, s)); have != want.stay {
			t.Errorf("%d stay; want %d", have, want.stay)
		}
	}
}
