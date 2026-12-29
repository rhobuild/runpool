// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"fmt"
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

// TestTheHistoryIsTheLastJobs, and of no runner that had none or that is not over. The order is that of
// their ends, and not that of their starts.
func TestTheHistoryIsTheLastJobs(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		over := func(id int64) func(*Tx) error { return inOrder(isAbsent(id), removes(id)) }
		update(t.T, s, inOrder(works("first", 1), works("second", 2), works("third", 3), works("no job", 4), starts(forProbe("a probe")),
			works("not removed", 6), says(6), finishes(6, End{}), completes("not removed", Job{Name: "build"}),
			finishes(3, End{}), completes("third", Job{Name: "build"}), over(3)))
		t.pass(time.Second)
		update(t.T, s, inOrder(says(1), finishes(1, End{}), uncounts(1, now().Add(time.Second)), over(1), says(2), finishes(2, End{}), completes("second", Job{Name: "test"}), over(2)))
		t.pass(time.Second)
		update(t.T, s, inOrder(finishes(4, End{NoJob: true}), over(4), finishes(5, End{}), removes(5)))
		var last []Runner
		total := 0
		if err := s.View(t.Context(), func(v *View) (err error) { last, total, err = v.History(2); return err }); err != nil {
			t.Fatal(err)
		}
		if len(last) != 2 || last[0].Name != "second" || last[0].Job.Name != "test" || last[1].Name != "first" || total != 3 {
			t.Errorf("of 3 jobs that are over it gives %+v, and says that there are %d", last, total)
		}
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
	update(t, s, inOrder(serves("1"), adds(wanted), made(7), works("first", 1), finishes(1, End{}), completes("first", Job{}), removes(1), isAbsent(1), goesBy(0)))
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
		"gateway error":   func(tx *Tx) error { return tx.SetGatewayError(1, "no answer", now()) },
		"gateway cleared": func(tx *Tx) error { return tx.ClearGatewayError(1) },
		"job started":     func(tx *Tx) error { return tx.RecordJobStarted(1, "first", Job{}) },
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
		INSERT INTO runners (name, purpose, scale_set_id, profile, image_reference, image_digest, nano_cpus, memory_bytes, swap_bytes,
			state, created_at, finished_at, removed_at, absent_from_assigned_jobs_since, absent_at_github_since)
		SELECT 'runner ' || i, 'job', 1, 'standard', 'java', '1', 1, 1, 0, 'removed', 1, 1, 2501 - i, 1, 1 FROM n`); err != nil {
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
		// The oldest go first, and here the last one that began is the oldest.
		if have := remembered(t, s); len(have) != want.stay || want.stay > 0 && have[want.stay-1] != fmt.Sprint("runner ", want.stay) {
			t.Errorf("%d stay, to %v; want the first %d", len(have), have[max(0, len(have)-1):], want.stay)
		}
	}
}

// TestASetIsForgottenAfterItsRunners, and a target after all that is of it: the
// history says of which set each runner was, and that row of which target.
func TestASetIsForgottenAfterItsRunners(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := caching(t.T)
		var volume string
		other := ofRepository(71)
		other.Profile = "large"
		update(t.T, s, inOrder(takes(1, "a runner", &volume), finishes(1, End{}), removes(1), adds(other), retires, isRetired,
			func(tx *Tx) error { return tx.RetireScaleSet(2) }))
		update(t.T, s, retiresVolume(volume))
		stay := func(when string, sets_, targets, volumes_ int) {
			t.Helper()
			t.pass(time.Millisecond)
			update(t.T, s, goesBy(aMonth))
			if have := [3]int{len(sets(t.T, s)), targetRows(t.T, s), len(volumes(t.T, s))}; have != [3]int{sets_, targets, volumes_} {
				t.Errorf("%s there are %d sets, %d targets and %d volumes; want %d, %d and %d", when, have[0], have[1], have[2], sets_, targets, volumes_)
			}
		}
		stay("while its runner is told", 2, 1, 1)
		t.pass(aMonth)
		stay("at the age of the runner", 1, 1, 1)
		update(t.T, s, func(tx *Tx) error { return tx.MarkScaleSetRetired(2) })
		stay("with no set, and a volume", 0, 1, 1)
		update(t.T, s, forgetsVolume(volume))
		stay("with nothing of it", 0, 0, 0)
	})
}
