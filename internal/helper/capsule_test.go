// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

const saysReady, saysBusy = `{"word":"ready","runner":"2.339.1"}`, `{"word":"busy"}`

// TestTheLifeOfACapsule, from its order to its end.
func TestTheLifeOfACapsule(t *testing.T) {
	l := newLife(t, "end with 7")
	l.run(t.Context())
	l.hears(saysReady)
	if _, err := io.WriteString(l.credential, marked+"\n"); err != nil {
		t.Fatal(err)
	}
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
	} {
		file, _, _ := strings.Cut(want, ":")
		if got := l.logs(file); got != want {
			t.Errorf("%s, and not %s", got, want)
		}
	}
	l.logs("the job is done")
	l.dockerFalls() // It lived when the capsule ended.
	if log := strings.Join(l.log.lines(), ""); strings.Contains(log, marked) || strings.Contains(log, "runpool-helper: ") {
		t.Errorf("its log is %s", log)
	}
}

// TestAJobHasWhatItsProfileGives: the files before anything is looked for or started, so
// that Docker itself may be one of them, and the variables in both Docker and the runner.
// The helper tells nothing of either.
func TestAJobHasWhatItsProfileGives(t *testing.T) {
	l := newLife(t, "")
	here, noFolder := os.Getwd()
	self, noProgram := os.Executable()
	ofImage := variable(l.order.Variables, "PATH")
	if err := errors.Join(noFolder, noProgram, os.Remove(ofImage+"/dockerd")); err != nil {
		t.Fatal(err)
	}
	l.order.Files = []protocol.File{given(t, "/etc/docker/daemon.json", inFile), {From: self, To: "/opt/dockerd", Execute: true}}
	l.order.Variables = append(l.order.Variables, "GIVEN=by the image")
	l.order.Overrides = []secret.Text{
		secret.Hide("READS=etc/docker/daemon.json"), secret.Hide("GIVEN=" + inValue), secret.Hide("PATH=" + here + "/opt:" + ofImage),
	}
	l.run(t.Context())
	l.hears(saysReady)
	if _, err := io.WriteString(l.credential, marked+"\n"); err != nil {
		t.Fatal(err)
	}
	l.hears(saysBusy)
	l.ends(0)
	if got, want := l.logs("Docker reads "), fmt.Sprintf("Docker reads etc/docker/daemon.json: %q, <nil>", inFile); got != want {
		t.Errorf("%s, and not %s", got, want)
	}
	if got := l.logs("GIVEN="); !strings.Contains(got, `"GIVEN=`+inValue+`"`) || strings.Contains(got, "by the image") {
		t.Errorf("the runner has %s", got)
	}
	if log := strings.Join(l.log.lines(), ""); strings.Contains(log, "runpool-helper: ") {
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
		{"its image lacks a program", func(l *life) { l.order.Runner[0] = "/none.sh" }, false, `{"word":"lacks","names":["the program /none.sh"]}`},
		{"its image lacks a user, and nobody knows whose the files are", func(l *life) {
			l.order.User, l.order.Files = "nobody-has-this-name", []protocol.File{given(l.t, "/proc", inFile)}
		}, false, `{"word":"lacks","names":["the user nobody-has-this-name"]}`},
		{"its profile hides the programs of its image", func(l *life) { l.gives("PATH=/nowhere") }, false,
			`{"word":"failed","why":"the profile hides what its image has, the program dockerd, the program containerd, the program runc, the program docker: its PATH `},
		{"its image lacks a program, and its profile hides others", func(l *life) {
			l.gives("PATH=/nowhere")
			l.order.Runner[0] = "/none.sh"
		}, false, `{"word":"lacks","names":["the program /none.sh"]}`},
		{"a file that nobody may run is in the place of its runner", func(l *life) {
			l.order.Runner[0] = l.put("/run.sh", "", 0o755)
			l.order.Files = []protocol.File{given(l.t, "/run.sh", inFile)}
		}, false, `{"word":"failed","why":"the profile hides what its image has, the program /`},
		{"its cgroup gives no limit", func(l *life) { put(l.t, "cgroup/cgroup.controllers", "", 0o644) }, false, `{"word":"failed","why":"the capsule was given no controller"}`},
		{"it has no way out", func(l *life) { l.capsule.at.route = func(netip.Addr) error { return errors.New("no route") } }, false, `{"word":"failed","why":"no route"}`},
		{"it has no file for the server of names", func(l *life) { l.capsule.at.names = "none" }, false, `{"word":"failed","why":"the server of names: open none: no such file or directory"}`},
		{"its cache is not there", func(l *life) { l.order.Cache, l.capsule.at.chown = "/none", os.Chown }, false, `{"word":"failed","why":"the folder of the cache: chown /none: no such file or directory"}`},
		{"a file of its profile has no place", func(l *life) {
			l.order.Files = []protocol.File{given(l.t, "/proc", inFile)}
		}, false, `{"word":"failed","why":"the file /proc: there is a folder in its place"}`},
		{"its Docker is no program", func(l *life) {
			l.gives("PATH=" + filepath.Dir(l.put("/opt/dockerd", inFile, 0o755)) + ":" + variable(l.order.Variables, "PATH"))
		}, false, `{"word":"failed","why":"start Docker: fork/exec /`},
		{"its Docker refuses its file", func(l *life) { l.order.Variables = append(l.order.Variables, "dockerd=refuse") }, false, `{"word":"failed","why":"Docker ended before it answered: exit status 1`},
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

func TestACapsuleWithAWrongOrderSaysWhy(t *testing.T) {
	for _, test := range []struct{ name, order, want string }{
		{"none", "", `{"word":"failed","why":"open order.json: no such file or directory"}`},
		{"one of a later version", `{"version":2,"more":1}`, `{"word":"failed","why":"the order: it is of another form: version 2, and this helper takes 1"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			l := newLife(t, "end with 7")
			l.docker = false
			if test.order != "" {
				put(t, "order.json", test.order, 0o600)
			}
			l.live(t.Context())
			l.hears(test.want)
			l.ends(protocol.NoRunner)
		})
	}
}

// TestACapsuleThatGetsNoCredentialEnds, and says no more than that it was ready.
func TestACapsuleThatGetsNoCredentialEnds(t *testing.T) {
	for _, test := range []struct {
		name, why string
		end       func(l *life, stop context.CancelCauseFunc)
	}{
		{"half of one comes", ": EOF", func(l *life, _ context.CancelCauseFunc) {
			if _, err := io.WriteString(l.credential, marked); err != nil {
				l.t.Error(err)
			}
			_ = l.credential.Close()
		}},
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
	l.run(t.Context())
	l.hears(saysReady)
	if _, err := io.WriteString(l.credential, marked+"\n"); err != nil {
		t.Fatal(err)
	}
	l.ends(protocol.NoRunner)
	if line := l.logs("runpool-helper: no runner started: "); strings.Contains(line, marked) {
		t.Errorf("its log is %q", line)
	}
}

// TestWhatTheRunnerLeftHoldsNoCapsule: it writes to the same log, and lives on.
func TestWhatTheRunnerLeftHoldsNoCapsule(t *testing.T) {
	l := newLife(t, "leave")
	l.run(t.Context())
	l.hears(saysReady)
	if _, err := io.WriteString(l.credential, marked+"\n"); err != nil {
		t.Fatal(err)
	}
	l.hears(saysBusy)
	l.ends(7)
}

func TestTheRunnerHasATimeToSayItsVersion(t *testing.T) {
	for after, want := range map[time.Duration]string{
		time.Hour:   `the version of the runner: it had 30s: ""`,
		time.Second: `the version of the runner: stopped: ""`,
	} {
		synctest.Test(t, func(t *testing.T) {
			ctx, stop := context.WithCancelCause(t.Context())
			time.AfterFunc(after, func() { stop(errors.New("stopped")) })
			c := Capsule{at: place{run: func(*exec.Cmd) error {
				<-time.After(2 * time.Hour)
				return errors.New("it did not start")
			}}}
			if _, err := c.version(ctx, booted{}); err == nil || err.Error() != want {
				t.Errorf("with a stop after %v, %v", after, err)
			}
		})
	}
}

// TestACapsuleThatNobodyHearsEnds: no credential would come to it.
func TestACapsuleThatNobodyHearsEnds(t *testing.T) {
	l := newLife(t, "end with 7")
	l.capsule.words = speaks(func() error { return errors.New("nobody hears it") })
	l.run(t.Context())
	l.within(func() error {
		if got := <-l.ended; got != protocol.NoRunner {
			return fmt.Errorf("it ends with %d", got)
		}
		return nil
	})
	l.logs(`runpool-helper: the word "ready": nobody hears it`)
}

// gives is a controller that does something before it gives the credential.
type gives func()

func (g gives) Read(line []byte) (int, error) {
	g()
	return copy(line, marked+"\n"), nil
}

// TestAnEndThatCameWithTheCredentialStartsNoRunner: the wait for the credential
// does not see it, and the look before the start does.
func TestAnEndThatCameWithTheCredentialStartsNoRunner(t *testing.T) {
	docker, fell := &daemon{done: make(chan struct{}), err: errors.New("exit status 1")}, make(chan struct{})
	close(fell)
	c := Capsule{
		in: gives(func() { docker.done = fell }), // The wait has the other one.
		at: place{start: func(*exec.Cmd) error { return errors.New("it was started") }},
	}
	_, err := c.begin(t.Context(), booted{order: protocol.Order{Runner: []string{"run.sh"}, Wait: 3600}, docker: docker})
	if err == nil || err.Error() != "Docker ended: exit status 1, and it said nothing" {
		t.Errorf("%v", err)
	}
}

// TestAStopThatCameAfterTheCredentialEndsTheRunner, and no job began.
func TestAStopThatCameAfterTheCredentialEndsTheRunner(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	l := newLife(t, "end at a stop")
	put(t, "proc/9/stat", "9 (Runner.Listener) S 5 0", 0o644)
	l.run(ctx)
	l.hears(saysReady)
	if _, err := io.WriteString(l.credential, marked+"\n"); err != nil {
		t.Fatal(err)
	}
	l.logs("it works")
	stop()
	l.ends(5)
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
		{"all is well", t.Context(), lives, "it was started"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := Capsule{at: place{start: func(*exec.Cmd) error { return errors.New("it was started") }}}
			if err := c.launch(test.ctx, test.docker, nil); err == nil || err.Error() != test.want {
				t.Errorf("%v", err)
			}
		})
	}
}
