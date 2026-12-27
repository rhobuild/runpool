// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"strings"
	"testing"
	"time"
)

func beats(loop LoopName, failed string) func(*Tx) error {
	return func(tx *Tx) error { return tx.RecordHeartbeat(loop, failed) }
}

func heartbeats(t *testing.T, s *Store) (all []Loop) {
	t.Helper()
	if err := s.View(t.Context(), func(v *View) (err error) { all, err = v.Loops(); return err }); err != nil {
		t.Fatal(err)
	}
	return all
}

// TestALoopThatFailsSaysSinceWhen: a pass that failed is a heartbeat like any other,
// and no good pass.
func TestALoopThatFailsSaysSinceWhen(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		passes := func(failed string, since time.Time) {
			t.Helper()
			update(t.T, s, beats(LoopCount, failed))
			same(t.T, "its last heartbeat", heartbeats(t.T, s)[1], Loop{Name: LoopCount, LastHeartbeatAt: now(), Error: failed, ErrorSince: since})
			t.pass(time.Minute)
		}
		passes("", time.Time{})
		first := now()
		passes("the store is full", first)
		passes("the store is full", first)
		passes("the engine does not answer", first)
		passes("", time.Time{})
		passes("the engine does not answer", now())
		same(t.T, "a loop that gave none", heartbeats(t.T, s)[2], Loop{Name: LoopDisk})
	})
}

// TestEveryLoopIsTold, also before its first heartbeat, or nobody would see one that
// never began.
func TestEveryLoopIsTold(t *testing.T) {
	dir := t.TempDir()
	want := []Loop{{Name: "sessions"}, {Name: "count"}, {Name: "disk"}, {Name: "network"}, {Name: "runner"}}
	s := enter(t, Open, dir)
	same(t, "a new store", heartbeats(t, s), want)
	if _, err := s.db.Exec("INSERT INTO loops (name, last_heartbeat_at) VALUES ('of another version', 1)"); err != nil {
		t.Fatal(err)
	}
	update(t, s, func(tx *Tx) error { // the change goes on
		if beats("another", "")(tx) == nil {
			t.Error("a loop that the program does not have gives a heartbeat")
		}
		return nil
	})
	same(t, "with a loop that only another version has", heartbeats(t, s), want)
	for _, loop := range want {
		update(t, s, beats(loop.Name, strings.Repeat("a", textLimit+1)))
	}
	closed(t, s)
	for i, have := range heartbeats(t, enter(t, OpenReadOnly, dir)) {
		if have.Name != want[i].Name || have.LastHeartbeatAt.IsZero() || len(have.Error) != textLimit {
			t.Errorf("%s gave its heartbeat at %s, with %d bytes", have.Name, have.LastHeartbeatAt, len(have.Error))
		}
	}
}
