package docker

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/client"
)

// TestCloseOnDoneClosesTheConnection: cancelling the context has to
// reach the hijacked connection itself.
//
// The client's context governs the dial and the protocol upgrade and
// stops there — once the connection is hijacked, a read on it blocks for
// as long as the container takes, and the deferred close cannot help
// because it is deferred inside the call that is blocked. An exec into a
// wedged container is unbounded without this, and one of those is held
// across the lock every launch waits on.
func TestCloseOnDoneClosesTheConnection(t *testing.T) {
	ours, theirs := net.Pipe()
	defer theirs.Close()
	attach := client.ExecAttachResult{HijackedResponse: client.NewHijackedResponse(ours, "")}

	ctx, cancel := context.WithCancel(t.Context())
	stop := closeOnDone(ctx, attach)
	defer stop()

	read := make(chan error, 1)
	go func() {
		buf := make([]byte, 1)
		_, err := theirs.Read(buf)
		read <- err
	}()

	select {
	case <-read:
		t.Fatal("the read returned before the context was cancelled")
	case <-time.After(50 * time.Millisecond):
	}

	cancel()
	select {
	case <-read:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelling the context did not reach the connection; the read is unbounded")
	}
}

// TestCloseOnDoneStopsWatching: the watcher must not outlive the call
// it belongs to.
//
// It exists only for the duration of one exec, and its context can be a
// long one — the tier's ceiling, or a launch budget of minutes. A
// watcher left running holds a goroutine and a connection reference for
// all of it, on every exec the controller makes.
//
// A connection that a later cancellation leaves open is what shows it: with
// nothing else to do in the bubble, a watcher that stayed has closed it.
func TestCloseOnDoneStopsWatching(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ours, theirs := net.Pipe()
		defer ours.Close()
		defer theirs.Close()
		ctx, cancel := context.WithCancel(t.Context())
		stop := closeOnDone(ctx, client.ExecAttachResult{HijackedResponse: client.NewHijackedResponse(ours, "")})

		stop()
		synctest.Wait()
		cancel()
		synctest.Wait()

		if err := theirs.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, err := theirs.Read(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("the read ended with %v: a watcher that was stopped closed the connection", err)
		}
	})
}
