// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

const saysReady, saysBusy = `{"word":"ready","runner":"2.339.1"}`, `{"word":"busy"}`

// TestTheLifeOfACapsule, from its order to its end.
func TestTheLifeOfACapsule(t *testing.T) {
	l := newLife(t, "end with 7")
	// Docker has the variables of the profile too, and finds its files as it starts.
	l.gives("READS=resolv.conf cgroup/cgroup.subtree_control etc/docker/daemon.json")
	l.order.Files = []protocol.File{given(t, "/etc/docker/daemon.json", "{}")}
	l.begins(t.Context())
	l.hears(saysBusy)
	l.ends(7)
	if want := []string{"Runner.Listener", "run.sh"}; !slices.Equal(l.started, want) {
		t.Errorf("it started %q, and not %q", l.started, want)
	}
	if l.gateway != theGateway {
		t.Errorf("its way out is by %v", l.gateway)
	}
	for _, want := range []string{
		`Docker reads resolv.conf: "nameserver 10.1.0.2\n", <nil>`,
		`Docker reads cgroup/cgroup.subtree_control: "+cpu +memory", <nil>`,
		`Docker reads etc/docker/daemon.json: "{}", <nil>`,
	} {
		file, _, _ := strings.Cut(want, ":")
		if got := l.logs(file); got != want {
			t.Errorf("%s, and not %s", got, want)
		}
	}
	l.logs("Docker serves")
	l.logs("Docker looks in " + protocol.BinFolder + ":" + l.order.Folder) // The image may have an iptables too.
	l.logs("the job is done")
	if log := strings.Join(l.log.lines(), ""); strings.Contains(log, marked) || strings.Contains(log, "runpool-helper: ") {
		t.Errorf("its log is %s", log)
	}
}

// TestACapsuleThatIsNotReadySaysWhy, in one word, and gets no credential.
func TestACapsuleThatIsNotReadySaysWhy(t *testing.T) {
	stopped, cancel := context.WithCancelCause(t.Context())
	cancel(errors.New("stopped"))
	for _, test := range []struct {
		name   string
		change func(*life)
		docker bool
		want   string
	}{
		{"its image lacks a user, and nobody knows whose the files are", func(l *life) {
			l.order.User, l.order.Files = "nobody-has-this-name", []protocol.File{given(l.t, "/proc", inFile)}
		}, false, `{"word":"lacks","names":["the user nobody-has-this-name"]}`},
		{"its image lacks a program, and its profile hides others", func(l *life) {
			l.gives("PATH=/nowhere")
			l.order.Runner[0] = "/none.sh"
		}, false, `{"word":"lacks","names":["the program /none.sh"]}`},
		{"its profile hides the programs of its image", func(l *life) { l.gives("PATH=/nowhere") }, false,
			`{"word":"failed","why":"the profile hides what its image has, the program dockerd, the program containerd, the program runc, the program docker: its PATH `},
		{"its cgroup gives no limit", func(l *life) { put(l.t, "cgroup/cgroup.controllers", "", 0o644) }, false, `{"word":"failed","why":"the capsule was given no controller"}`},
		{"it has no way out", func(l *life) { l.capsule.at.route = func(netip.Addr) error { return errors.New("no route") } }, false, `{"word":"failed","why":"no route"}`},
		{"a file of its profile has no place", func(l *life) {
			l.order.Files = []protocol.File{given(l.t, "/proc", inFile)}
		}, false, `{"word":"failed","why":"the file /proc: there is a folder in its place"}`},
		{"its Docker refuses its file", func(l *life) { l.order.Variables = append(l.order.Variables, "dockerd=refuse") }, false, `{"word":"failed","why":"Docker ended before it answered: exit status 1: ` + refusal},
		{"it is told to stop", nil, true, `{"word":"failed","why":"Docker did not answer: stopped`},
		{"its user may not use Docker", func(l *life) { l.order.User = "daemon" }, true, `{"word":"lacks","names":["a group that lets the user daemon use docker.sock"]}`},
		{"its runner says no version", func(l *life) { l.capsule.at.run = func(*exec.Cmd) error { return nil } }, true, `{"word":"failed","why":"the version of the runner: it says none: \"\""}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			l := newLife(t, "end with 7")
			l.docker = test.docker
			l.gives("GIVEN=" + inValue)
			ctx := stopped
			if test.change != nil {
				test.change(l)
				ctx = t.Context()
			}
			l.run(ctx)
			l.hears(test.want)
			l.ends(protocol.NoRunner)
			if slices.Contains(l.started, "run.sh") {
				t.Error("it started the runner")
			}
			if line := l.logs("runpool-helper: "); strings.Contains(line, inValue) || strings.Contains(line, inFile) {
				t.Errorf("its log is %q", line)
			}
		})
	}
}

// TestACapsuleThatGetsNoCredentialEnds, and says no more than that it was ready.
func TestACapsuleThatGetsNoCredentialEnds(t *testing.T) {
	for _, test := range []struct {
		name, why string
		end       func(l *life, stop context.CancelCauseFunc)
	}{
		{"it is told to stop", "stopped", func(_ *life, stop context.CancelCauseFunc) { stop(errors.New("stopped")) }},
		{"its Docker falls", "before Docker ended", func(l *life, _ context.CancelCauseFunc) { l.dockerFalls() }},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, stop := context.WithCancelCause(t.Context())
			defer stop(nil)
			l := newLife(t, "end with 7")
			l.run(ctx)
			l.hears(saysReady)
			test.end(l, stop)
			l.ends(protocol.NoRunner)
			if line := l.logs("runpool-helper: no runner started: "); !strings.HasSuffix(line, test.why) || strings.Contains(line, marked) {
				t.Errorf("its log is %q, and not %q", line, test.why)
			}
			if slices.Contains(l.started, "run.sh") {
				t.Error("it started the runner")
			}
		})
	}
}

func TestTheCredentialIsWaitedForAsLongAsTheOrderSays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		in, giver := io.Pipe()
		defer func() { _ = giver.Close() }() // It ends the reader that is left.
		_, err := Capsule{in: in}.begin(t.Context(), booted{order: protocol.Order{Wait: 90}, docker: &daemon{}})
		if want := "no credential came: it had 1m30s"; err == nil || err.Error() != want {
			t.Errorf("%v", err)
		}
	})
}

func TestARunnerThatDoesNotStartIsNoRunner(t *testing.T) {
	l := newLife(t, "end with 7")
	put(t, l.order.Folder+"/no-program", "it is a text", 0o755)
	l.order.Runner[0] = l.order.Folder + "/no-program"
	l.begins(t.Context())
	l.ends(protocol.NoRunner)
	if line := l.logs("runpool-helper: no runner started: "); strings.Contains(line, marked) {
		t.Errorf("its log is %q", line)
	}
}

// TestWhatTheRunnerLeftHoldsNoCapsule: it writes to the same log, and lives on.
func TestWhatTheRunnerLeftHoldsNoCapsule(t *testing.T) {
	l := newLife(t, "leave")
	l.begins(t.Context())
	l.hears(saysBusy)
	l.ends(7)
}

func TestTheRunnerHasATimeToSayItsVersion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := Capsule{at: place{run: func(*exec.Cmd) error {
			<-time.After(2 * time.Hour)
			return errors.New("it did not start")
		}}}
		if _, err := c.version(t.Context(), booted{}); err == nil || err.Error() != `the version of the runner: it had 30s: ""` {
			t.Errorf("%v", err)
		}
	})
}

// TestNoRunnerStartsAfterTheLastLook: what came together with the credential ends
// the capsule, and no job is lost.
func TestNoRunnerStartsAfterTheLastLook(t *testing.T) {
	over, stop := context.WithCancelCause(t.Context())
	stop(errors.New("stopped"))
	lives, fell := &daemon{done: make(chan struct{})}, &daemon{done: make(chan struct{}), err: errors.New("exit status 1")}
	close(fell.done)
	for _, test := range []struct {
		name   string
		ctx    context.Context
		docker *daemon
		want   string
	}{
		{"it is told to stop", over, lives, "stopped"},
		{"its Docker fell", t.Context(), fell, "Docker ended: exit status 1, and it said nothing"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := Capsule{at: place{start: func(*exec.Cmd) error { return errors.New("it was started") }}}
			if err := c.launch(test.ctx, test.docker, nil); err == nil || err.Error() != test.want {
				t.Errorf("%v", err)
			}
		})
	}
}
