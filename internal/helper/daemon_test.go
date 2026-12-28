// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// within gives what a wait gives. One that does not end fails its test after a
// minute, or after a sixth of the time that the tests have left, so that the test
// is named before the limit of its package ends.
func within(t *testing.T, wait func() error) error {
	t.Helper()
	patience := time.Minute
	if end, ok := t.Deadline(); ok {
		patience = min(patience, time.Until(end)/6)
	}
	got := make(chan error, 1)
	go func() { got <- wait() }()
	select {
	case err := <-got:
		return err
	case <-time.After(patience):
		t.Fatalf("it still waits after %v", patience)
		return nil
	}
}

// TestTheEndOfDockerIsToldAfterItsLastWords, which have no end while a program that it left
// holds its log, or while the log takes nothing.
func TestTheEndOfDockerIsToldAfterItsLastWords(t *testing.T) {
	for read, told := range map[time.Duration]time.Duration{999 * time.Millisecond: 999 * time.Millisecond, time.Hour: time.Second} {
		synctest.Test(t, func(t *testing.T) {
			d := &daemon{done: make(chan struct{}), read: make(chan struct{})}
			begun := time.Now()
			time.AfterFunc(read, func() { close(d.read) })
			go d.ended(nil)
			<-d.done
			if after := time.Since(begun); after != told || d.err == nil || d.err.Error() != "exit status 0" {
				t.Errorf("it is told after %v: %v", after, d.err)
			}
		})
	}
}

func TestDockerIsNotWaitedForWithoutEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &daemon{done: make(chan struct{})}
		if err := d.answers(t.Context(), "none.sock"); !errors.Is(err, errNoTime) {
			t.Errorf("%v", err)
		}
	})
}

// TestTheLastWordsOfDockerAreWhole, as Docker 29 writes them.
func TestTheLastWordsOfDockerAreWhole(t *testing.T) {
	const (
		json   = `{"error":"it falls","level":"info","msg":"Daemon shutdown complete"}`
		first  = "failed to create NAT chain DOCKER: iptables failed: iptables --wait -t nat -N DOCKER: Permission denied"
		second = " (exit status 4)"
	)
	for _, test := range []struct{ name, said, want string }{
		{"a log alone", logged + "\n" + json + "\n", json},
		{"an error after the log", logged + "\n" + refusal + "\n", refusal},
		{"an error of iptables, after a log of JSON", json + "\n" + first + "\n" + second + "\n", first + second},
		{"more than is kept", strings.Repeat("a", 5*kept) + "\n" + logged + " \r\n\n", logged},
		{"an error that the log goes on after", first + "\n" + logged + "\n", logged},
	} {
		t.Run(test.name, func(t *testing.T) {
			var l last
			if _, err := l.Write([]byte(test.said)); err != nil {
				t.Fatal(err)
			}
			if got := l.words(); got != test.want || len(l.text) > kept {
				t.Errorf("%q, of %d bytes", got, len(l.text))
			}
		})
	}
}

func TestWhoMayUseDockerIsReadAsTheKernelReadsIt(t *testing.T) {
	t.Chdir(t.TempDir()) // The folders above it are of the system, and may be closed.
	socket := put(t, "docker.sock", "", 0o600)
	if os.Getuid() == 0 { // The owner has to be another than root.
		for _, path := range []string{".", socket} {
			if err := os.Chown(path, 1001, 1001); err != nil {
				t.Fatal(err)
			}
		}
	}
	info, err := os.Stat(socket)
	if err != nil {
		t.Fatal(err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("it has no owner")
	}
	const other = 2000000001 // no system has given it to anybody
	owner := identity{user: stat.Uid, group: stat.Gid}
	first := identity{user: other, group: stat.Gid}
	among := identity{user: other, group: other, groups: []uint32{other, stat.Gid}}
	another := identity{user: other, group: other, groups: []uint32{other}}
	for _, test := range []struct {
		name         string
		id           identity
		mode, folder os.FileMode
		want         bool
	}{
		{"root", identity{group: other}, 0o000, 0o700, true},
		{"the owner, when all but it may", owner, 0o577, 0o755, false},
		{"one of its first group", first, 0o020, 0o710, true},
		{"one of its other groups", among, 0o020, 0o710, true},
		{"another, when all may", another, 0o002, 0o701, true},
		{"another, when all but it may", another, 0o775, 0o755, false},
		{"one of its other groups, in a folder that it may not pass", among, 0o777, 0o767, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := errors.Join(os.Chmod(socket, test.mode), os.Chmod(".", test.folder)); err != nil {
				t.Fatal(err)
			}
			if got, err := mayUse(socket, test.id); err != nil || got != test.want {
				t.Errorf("it gives %t, %v", got, err)
			}
		})
	}
}
