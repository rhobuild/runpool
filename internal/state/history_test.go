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
			if more, err := tx.ForgetHistory(age); err != nil || !more {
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

// TestARunnerIsForgottenAtItsAge, which begins when it is removed, whatever came
// after that.
func TestARunnerIsForgottenAtItsAge(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		update(t.T, s, inOrder(works("first", 1), finishes(1, End{}), removes(1), works("second", 2), finishes(2, End{})))
		t.pass(time.Hour)
		update(t.T, s, inOrder(removes(2), isAbsent(1), isAbsent(2), completes("first", Job{}), completes("second", Job{})))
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
			works("over", 1), finishes(1, End{}), completes("over", Job{}), isAbsent(1), removes(1),
			works("still counted", 2), finishes(2, End{}), isAbsent(2), removes(2),
			works("at GitHub", 3), finishes(3, End{}), completes("at GitHub", Job{}), removes(3),
			works("not removed", 4), finishes(4, End{}), completes("not removed", Job{}), isAbsent(4),
			works("at work", 5),
			starts(forProbe("a probe")), finishes(6, End{}), removes(6)))
		stay := []string{"still counted", "at GitHub", "not removed", "at work"}
		update(t.T, s, goesBy(0))
		same(t.T, "in the moment of its end", remembered(t.T, s), stay)
		t.pass(12 * aMonth)
		before := runners(t.T, s)
		update(t.T, s, goesBy(0))
		same(t.T, "after a year", remembered(t.T, s), stay)
		same(t.T, "what is known of those that stay", runners(t.T, s), before)
		update(t.T, s, inOrder(uncounts(1, now()), isAbsent(3), removes(4), goesBy(0)))
		same(t.T, "once each has what it lacked", remembered(t.T, s), []string{"at work"})
	})
}

// TestALateWordReachesNoOtherRunner: whoever watched a runner may speak of it once
// more after it is forgotten, and a new one is there by then.
func TestALateWordReachesNoOtherRunner(t *testing.T) {
	dir := t.TempDir()
	s := enter(t, Open, dir)
	update(t, s, inOrder(adds(wanted), made(7), works("first", 1), finishes(1, End{}), completes("first", Job{}), removes(1), isAbsent(1), goesBy(0)))
	same(t, "the first is over", remembered(t, s), nil)
	closed(t, s)
	s = enter(t, Open, dir)
	for i, state := range []RunnerState{RunnerCreating, RunnerProvisioned, RunnerRegistered, RunnerFinished, RunnerRemoved} {
		steps := []func(int64) func(*Tx) error{provisions, registers, finishesWith(End{}), removes}[:i]
		update(t, s, func(tx *Tx) error { return lives(tx, forJob(string(state)), steps...) })
	}
	before := runners(t, s)
	if len(before) != 5 {
		t.Fatalf("there are %d runners; want one in each state", len(before))
	}
	for name, word := range map[string]func(*Tx) error{
		"provisioned": provisions(1), "registered": registers(1), "busy": says(1), "finished": finishes(1, End{}), "removed": removes(1), "absent": isAbsent(1),
		"gateway error":   func(tx *Tx) error { return tx.SetGatewayError(1, "no answer") },
		"gateway cleared": func(tx *Tx) error { return tx.ClearGatewayError(1) },
		"job started":     func(tx *Tx) error { return tx.RecordJobStarted("first", Job{}) },
		"job completed":   completes("first", Job{}),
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
		INSERT INTO runners (name, purpose, scale_set_id, profile, image_digest, nano_cpus, memory_bytes, swap_bytes,
			state, created_at, removed_at, absent_from_assigned_jobs_since, absent_at_github_since)
		SELECT 'runner ' || i, 'job', 1, 'standard', 'sha256:1', 1, 1, 0, 'removed', 1, 1, 1, 1 FROM n`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		more bool
		stay int
	}{{true, 1500}, {true, 500}, {false, 0}, {false, 0}} {
		update(t, s, func(tx *Tx) error {
			more, err := tx.ForgetHistory(time.Hour)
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
