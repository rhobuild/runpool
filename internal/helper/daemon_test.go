// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/order"
)

// start gives a Docker that acts.
func start(t *testing.T, act string, log io.Writer) *daemon {
	t.Helper()
	d, err := startDaemon(order.Order{Variables: []string{"PATH=" + stage(t, "dockerd"), "ACT=" + act}}, log)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// within gives what a wait gives. One that does not end is told after 5 s.
func within(t *testing.T, wait func() error) error {
	t.Helper()
	got := make(chan error, 1)
	go func() { got <- wait() }()
	select {
	case err := <-got:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("it still waits after 5 s")
		return nil
	}
}

// end waits for the end of a Docker and says how it was.
func end(d *daemon) func() error {
	return func() error {
		<-d.done
		return d.err
	}
}

// listen gives a socket in a folder of its own. Its path is a short one, since
// the system takes some hundred bytes.
func listen(t *testing.T) net.Listener {
	t.Helper()
	t.Chdir(t.TempDir())
	listener, err := net.Listen("unix", "docker.sock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() }) // A server may have closed it.
	return listener
}

func TestDockerIsStartedAsTheImageSaysIt(t *testing.T) {
	t.Setenv("OF_THE_HELPER", "1")
	folder := stage(t, "dockerd")
	variables := []string{"PATH=" + folder, "ACT=tell", "HTTPS_PROXY=http://proxy.example:3128"}
	var log bytes.Buffer
	d, err := startDaemon(order.Order{Variables: variables}, &log)
	if err != nil {
		t.Fatal(err)
	}
	if err := within(t, end(d)); err == nil || err.Error() != "exit status 0" {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%q %q\n", []string{}, append(slices.Clone(variables[1:]), "PATH="+order.BinFolder+":"+folder))
	if log.String() != want {
		t.Errorf("its arguments and variables are %s, and not %s", &log, want)
	}
}

func TestADockerThatDoesNotStartIsAnError(t *testing.T) {
	folder := t.TempDir()
	o := order.Order{Variables: []string{"PATH=" + folder}}
	if _, err := startDaemon(o, io.Discard); err == nil {
		t.Error("it starts with no dockerd")
	}
	put(t, folder+"/dockerd", "no program", 0o755)
	if _, err := startDaemon(o, io.Discard); err == nil {
		t.Error("it starts a text")
	}
}

func TestWhatDockerRefusesIsNamed(t *testing.T) {
	var log bytes.Buffer
	d := start(t, "refuse", &log)
	err := within(t, func() error { return d.answers(t.Context(), "none.sock") })
	if want := "Docker ended before it answered: exit status 1: " + refusal; err == nil || err.Error() != want {
		t.Errorf("%v", err)
	}
	if want := logged + "\n" + refusal + "\n"; log.String() != want {
		t.Errorf("its log is %q", &log)
	}
}

func TestTheFallOfDockerIsHeard(t *testing.T) {
	for _, test := range []struct{ name, act, why string }{
		{"in silence", "fall", "exit status 1"},
		{"with 0", "finish", "exit status 0"},
		{"with a child that holds its pipe", "leave", "exit status 1"},
		{"with 0 and a child that holds its pipe", "leave with 0", "exit status 0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			d := start(t, test.act, io.Discard)
			err := within(t, func() error { return d.answers(t.Context(), "none.sock") })
			if want := "Docker ended before it answered: " + test.why + ", and it said nothing"; err == nil || err.Error() != want {
				t.Errorf("%v", err)
			}
			if err := within(t, end(d)); err == nil || err.Error() != test.why {
				t.Errorf("whoever looks later sees %v", err)
			}
		})
	}
}

// slow is a log that takes nothing until the program has ended, which it tells
// it to do. It has the number of that program.
type slow chan int

func (s slow) Write(text []byte) (int, error) {
	pid := <-s
	s <- pid
	again := time.NewTicker(10 * time.Millisecond)
	defer again.Stop()
	for syscall.Kill(pid, syscall.SIGTERM) == nil {
		<-again.C
	}
	<-again.C // Who tells the end before the last words has told it by now.
	return len(text), nil
}

func TestTheLastWordsAreReadBeforeTheEndIsTold(t *testing.T) {
	log := make(slow, 1)
	d := start(t, "refuse when told", log)
	log <- d.pid
	if err := within(t, end(d)); err == nil || d.said.words() != refusal {
		t.Errorf("%v, and it said %q", err, d.said.words())
	}
	// Nothing holds its pipe any more, so its log has an end.
	if err := within(t, func() error { <-d.read; return nil }); err != nil {
		t.Error(err)
	}
}

// TestTheFallOfDockerIsHeardBesideALogThatTakesNothing: the log of a capsule is
// read by the Docker of the machine, which may be stopped.
func TestTheFallOfDockerIsHeardBesideALogThatTakesNothing(t *testing.T) {
	reader, log := io.Pipe()
	defer func() { _ = reader.Close() }() // From then on the log fails, and nobody waits for it.
	d := start(t, "refuse", log)
	if err := within(t, end(d)); err == nil || err.Error() != "exit status 1" {
		t.Errorf("%v", err)
	}
}

func TestDockerIsNotWaitedForWithoutEnd(t *testing.T) {
	stopped := errors.New("stopped")
	for _, test := range []struct {
		name string
		stop time.Duration
		want error
	}{
		{"it never answers", 3 * time.Minute, errNoTime},
		{"a stop comes first", time.Minute, stopped},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeoutCause(t.Context(), test.stop, stopped)
				defer cancel()
				d := &daemon{done: make(chan struct{})}
				if err := d.answers(ctx, "none.sock"); !errors.Is(err, test.want) {
					t.Errorf("%v", err)
				}
			})
		})
	}
}

// TestAStopIsHeardWhileDockerAnswersNothing, as when it has its socket already
// and is not ready. The stop ends the wait, and Docker lives on.
func TestAStopIsHeardWhileDockerAnswersNothing(t *testing.T) {
	socket := listen(t).Addr().String()
	reader, log := io.Pipe()
	d := start(t, "stay", log)
	lines := bufio.NewReader(reader)
	if _, err := lines.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	stopped := errors.New("stopped")
	ctx, stop := context.WithCancelCause(t.Context())
	stop(stopped)
	err := within(t, func() error { return d.answers(ctx, socket) })
	if !errors.Is(err, stopped) || !strings.HasSuffix(err.Error(), ": it starts") {
		t.Errorf("%v", err)
	}
	if _, err := lines.ReadString('\n'); err != nil {
		t.Errorf("Docker says no more: %v", err)
	}
	if err := syscall.Kill(d.pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := within(t, end(d)); err == nil || err.Error() != "signal: killed" {
		t.Errorf("it ended by %v", err)
	}
}

func TestDockerIsReadyWhenItSaysSo(t *testing.T) {
	listener := listen(t)
	var asked atomic.Int32
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) == 1 || r.URL.Path != "/_ping" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})}
	go func() {
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	}()
	defer func() { _ = server.Close() }() // What counts is what it was asked.
	d := &daemon{done: make(chan struct{})}
	if err := within(t, func() error { return d.answers(t.Context(), listener.Addr().String()) }); err != nil {
		t.Error(err)
	}
	if got := asked.Load(); got != 2 {
		t.Errorf("it was asked %d times", got)
	}
}

func TestTheEndOfWhatDockerSaidIsKept(t *testing.T) {
	var l last
	for _, text := range []string{strings.Repeat("a", 5*kept), "\n" + logged[:20], logged[20:] + " \r\n", "\n"} {
		if n, err := l.Write([]byte(text)); n != len(text) || err != nil {
			t.Errorf("it took %d bytes of %d, %v", n, len(text), err)
		}
		if len(l.text) > kept {
			t.Errorf("it keeps %d bytes", len(l.text))
		}
	}
	if got := l.words(); got != logged {
		t.Errorf("it gives %q", got)
	}
}

// TestTheLastWordsOfDockerAreWhole, as Docker 29 writes them.
func TestTheLastWordsOfDockerAreWhole(t *testing.T) {
	const (
		json   = `{"error":"it falls","level":"info","msg":"Daemon shutdown complete"}`
		first  = "failed to create NAT chain DOCKER: iptables failed: iptables --wait -t nat -N DOCKER: Permission denied"
		second = " (exit status 4)"
	)
	long := strings.Repeat("it falls; ", 70) + "it fell"
	for _, test := range []struct{ name, said, want string }{
		{"nothing", "\n \n", ""},
		{"a log alone", logged + "\n" + json + "\n", json},
		{"an error after the log", logged + "\n" + refusal + "\n", refusal},
		{"an error of iptables", logged + "\n" + first + "\n" + second + "\n", first + second},
		{"an error of iptables, after a log of JSON", json + "\n" + first + "\n" + second + "\n", first + second},
		{"a long error, which the log has too", logged + long + "\n" + long + "\n", long},
		{"an error that the log goes on after", first + "\n" + logged + "\n", logged},
	} {
		t.Run(test.name, func(t *testing.T) {
			var l last
			if _, err := l.Write([]byte(test.said)); err != nil {
				t.Fatal(err)
			}
			if got := l.words(); got != test.want {
				t.Errorf("%q", got)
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
		{"the owner", owner, 0o200, 0o700, true},
		{"the owner, when all but it may", owner, 0o577, 0o755, false},
		{"one of its first group", first, 0o020, 0o710, true},
		{"one of its first group, when all but it may", first, 0o757, 0o755, false},
		{"one of its other groups", among, 0o020, 0o710, true},
		{"one of its other groups, when all but it may", among, 0o757, 0o755, false},
		{"another", another, 0o002, 0o701, true},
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
	if _, err := mayUse(socket+"/none", identity{}); err == nil {
		t.Error("a socket that is not there lets somebody in")
	}
}
