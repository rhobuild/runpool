// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package app

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/assignment"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/legacy/store"
)

// messages hands over one message again and again, as GitHub does while nobody
// acknowledges it, and then waits as a poll with nothing new does.
type messages struct {
	stubSession
	message githubactions.Message
	times   int
}

func (m *messages) Receive(ctx context.Context) (*githubactions.Message, error) {
	m.mu.Lock()
	m.receives++
	last := m.receives > m.times
	m.mu.Unlock()
	if last {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	message := m.message
	return &message, nil
}

// looping runs the loop of the binding to the end of the test.
func (h *harness) looping(t *testing.T, session providerSession) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	h.bind.session = session
	go func() {
		defer close(done)
		h.srv.supervisor.loop(ctx, h.bind)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

// TestAMessageThatIsNotAcknowledgedIsAskedForWithAPause: GitHub answers with it
// at once each time, so without a pause this program calls it with no end.
func TestAMessageThatIsNotAcknowledgedIsAskedForWithAPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, 1)
		session := &messages{message: githubactions.Message{ID: 1}, times: 100}
		session.ackErr = errors.New("it was not taken")
		h.looping(t, session)
		time.Sleep(10*pollBackoff - time.Second)
		if asked, _ := session.counts(); asked != 10 {
			t.Errorf("it asked %d times in the time of 10 pauses", asked)
		}
	})
}

// TestAJobStartsAsSoonAsItsMessageIsKept, also when GitHub does not take the
// acknowledgement: the job is in the store, and the pause is not for it.
func TestAJobStartsAsSoonAsItsMessageIsKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, 1)
		session := &messages{times: 1, message: githubactions.Message{
			ID: 1, Assigned: []assignment.WorkloadAssignment{demand("job", "app", 1)}, Statistics: &githubactions.Statistics{Assigned: 3},
		}}
		session.ackErr = errors.New("it was not taken")
		h.looping(t, session)
		synctest.Wait()
		if started := len(h.launchedAttempts()); started != 1 {
			t.Errorf("%d jobs started before the pause; want 1", started)
		}
		_, bindings := h.srv.alloc.PoolReport("standard")
		if len(bindings) != 1 || bindings[0].AssignedDemand != 3 {
			t.Errorf("GitHub says that 3 jobs wait, and the count has %+v", bindings)
		}
	})
}

// changingDisk is one whose room a test changes while the program measures it.
// With less than nothing, it cannot be measured.
type changingDisk struct {
	fakeProbe
	room atomic.Int64
}

func (d *changingDisk) ProbeFilesystemFree(context.Context, string, assignment.InstanceID) (engine.FilesystemFree, error) {
	room := d.room.Load()
	if room < 0 {
		return engine.FilesystemFree{}, errors.New("the engine does not answer")
	}
	return engine.FilesystemFree{FreeBytes: room, FreeInodes: 1 << 20}, nil
}

// TestTheDiskIsMeasuredAgain, so a disk that fills while the program runs closes
// the door, one that gets room opens it, and one of which nothing is known is
// taken for full.
func TestTheDiskIsMeasuredAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, 1)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		changing := &changingDisk{}
		h.srv.disk.probe = changing
		go h.srv.disk.run(ctx)
		for _, test := range []struct {
			free   int64
			closed bool
		}{{0, true}, {1 << 40, false}, {-1, true}} {
			changing.room.Store(test.free)
			time.Sleep(monitorInterval)
			synctest.Wait()
			if closed := h.srv.currentPressure().AdmissionClosed(); closed != test.closed {
				t.Errorf("with %d bytes free the door is closed: %t", test.free, closed)
			}
		}
	})
}

// TestAPlaceComesBackWithTheLastOfWhatTheJobHad: a job whose capsule is still
// there uses the machine, whoever else thinks that it ended.
func TestAPlaceComesBackWithTheLastOfWhatTheJobHad(t *testing.T) {
	for state, want := range map[store.LeaseState]int{store.LeaseQuarantined: 1, store.LeaseReleased: 0} {
		h := newHarness(t, 1)
		lease := h.leased(t, state)
		if !h.srv.alloc.TryReserve(h.bind.key) {
			t.Fatal("there is no place for the job")
		}
		h.srv.executor.releaseCreditIfDone(h.bind, lease.ID)
		if taken := h.srv.alloc.Active(h.bind.key); taken != want {
			t.Errorf("a lease that is %s takes %d places; want %d", state, taken, want)
		}
	}
}

// TestNothingStartsThatTheStoreDoesNotKnow: after a crash, what the store says
// is all there is to tell a job that may have run from one that did not.
func TestNothingStartsThatTheStoreDoesNotKnow(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, store.DefaultRetryBudget)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h := newHarnessOnStore(t, st, 1)
	db, err := sql.Open("sqlite", store.DSN(filepath.Join(dir, store.DatabaseFile)))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), `CREATE TRIGGER refuse BEFORE UPDATE ON assignment_attempts
		WHEN NEW.execution_evidence = 'execution_start_authorized' BEGIN SELECT RAISE(ABORT, 'the disk is full'); END`); err != nil {
		t.Fatal(err)
	}
	jobs := &fakeCapsule{}
	lease, _ := runFaulted(t, h, jobs, &fakeRegistry{}, &fakeWaiter{}, "job")
	if jobs.starts != 0 {
		t.Error("the job started, and the store does not say that it may have")
	}
	if got := reloadLease(t, h, lease.ID); got.State != store.LeaseReleased {
		t.Errorf("its lease ended %s; want it released", got.State)
	}
}
