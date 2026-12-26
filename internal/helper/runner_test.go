// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// marked is a credential that is looked for wherever it must not be. It opens
// nothing.
const marked = "a-marked-credential-of-this-test"

func TestTheCredentialIsOneWholeLine(t *testing.T) {
	for _, test := range []struct{ name, input, want string }{
		{"a line", marked + "\n", marked},
		{"a line of Windows", marked + "\r\n", marked},
		{"a line and more", marked + "\nmore\n", marked},
		{"a line with no end", marked, ""},
		{"an empty line", "\n" + marked + "\n", ""},
		{"nothing", "", ""},
		{"the longest line", strings.Repeat("x", 64<<10-1) + "\n", strings.Repeat("x", 64<<10-1)},
		{"a line that is too long", marked + strings.Repeat("x", 64<<10) + "\n", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := credential(t.Context(), strings.NewReader(test.input), time.Hour, nil)
			if got != test.want || (err == nil) != (test.want != "") {
				t.Errorf("%d bytes, %v", len(got), err)
			}
			if err != nil && strings.Contains(err.Error(), marked) {
				t.Errorf("the error tells the credential: %v", err)
			}
		})
	}
}

func TestACapsuleDoesNotWaitForEver(t *testing.T) {
	stopped, later := errors.New("stopped"), errors.New("another limit, which is later")
	for _, test := range []struct {
		name, want string
		after      time.Duration
	}{
		{"nobody comes", "no credential came: it had 1m0s", time.Minute},
		{"it is told to stop", "no credential came: stopped", time.Second},
		{"Docker falls", "no credential came before Docker ended", time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				in, giver := io.Pipe()
				defer func() { _ = giver.Close() }() // It ends the reader that is left.
				limit, cancel := context.WithTimeoutCause(t.Context(), time.Hour, later)
				defer cancel()
				ctx, stop := context.WithCancelCause(limit)
				defer stop(nil)
				fell := make(chan struct{})
				switch test.name {
				case "it is told to stop":
					time.AfterFunc(test.after, func() { stop(stopped) })
				case "Docker falls":
					time.AfterFunc(test.after, func() { close(fell) })
				}
				began := time.Now()
				got, err := credential(ctx, in, time.Minute, fell)
				if got != "" || err == nil || err.Error() != test.want || time.Since(began) != test.after {
					t.Errorf("after %v it ended with %v", time.Since(began), err)
				}
			})
		})
	}
}

// theImage is GitHub's own, and theRunner is its user.
var (
	theImage = protocol.Order{
		Folder: "/home/runner", Runner: []string{"/home/runner/run.sh", "--once"}, Listener: "/home/runner/bin/Runner.Listener",
		Variables: []string{"PATH=/of/the/image", "ACTIONS_RUNNER_PRINT_LOG_TO_STDOUT=1", "RUNNER_MANUALLY_TRAP_SIG=", "OF_THE_IMAGE=1"},
	}
	theRunner = identity{name: "runner", home: "/home/runner", user: 1001, group: 1001, groups: []uint32{1001, 123}}
)

// TestTheRunnerWorksAsTheImageSays, when it does a job and when it is asked for
// its version.
func TestTheRunnerWorksAsTheImageSays(t *testing.T) {
	for name, command := range map[string]func(protocol.Order, identity) *exec.Cmd{
		"for a job":       func(o protocol.Order, id identity) *exec.Cmd { return runner(o, id, marked, io.Discard) },
		"for its version": func(o protocol.Order, id identity) *exec.Cmd { return versionCommand(t.Context(), o, id, io.Discard) },
	} {
		t.Run(name, func(t *testing.T) {
			check := func(o protocol.Order, want map[string]string) {
				t.Helper()
				got := command(o, theRunner)
				for name, value := range want {
					if given := variable(got.Env, name); given != value {
						t.Errorf("its %s is %q, and not %q", name, given, value)
					}
				}
			}
			got := command(theImage, theRunner)
			if want := (&syscall.Credential{Uid: 1001, Gid: 1001, Groups: []uint32{1001, 123}}); got.SysProcAttr == nil || !reflect.DeepEqual(got.SysProcAttr.Credential, want) {
				t.Errorf("it is another user than %+v", want)
			}
			if got.Dir != "/home/runner" {
				t.Errorf("it works in %q", got.Dir)
			}
			check(theImage, map[string]string{
				"PATH": "/of/the/image", "HOME": "/home/runner", "USER": "runner", "LOGNAME": "runner", "OF_THE_IMAGE": "1",
			})
			o := theImage
			o.Variables = nil
			check(o, map[string]string{"PATH": imagePath(nil)})
			o.Variables = []string{"HOME=/data", "USER=builder", "LOGNAME=builder"}
			check(o, map[string]string{"HOME": "/data", "USER": "builder", "LOGNAME": "builder"})
		})
	}
}

// TestARunnerIsAskedToPassOnAStop: run.sh of GitHub does it when this one is set,
// and an image may have forgotten it.
func TestARunnerIsAskedToPassOnAStop(t *testing.T) {
	if got := variable(runner(theImage, theRunner, marked, io.Discard).Env, "RUNNER_MANUALLY_TRAP_SIG"); got == "" {
		t.Error("a stop ends run.sh and leaves the runner behind")
	}
}

// TestARunnerWorksForAnImageOfRoot: run.sh of GitHub refuses root when this one is
// not set, and by then the credential was given.
func TestARunnerWorksForAnImageOfRoot(t *testing.T) {
	root := identity{name: "root", home: "/root", groups: []uint32{0}}
	if got := variable(runner(theImage, root, marked, io.Discard).Env, "RUNNER_ALLOW_RUNASROOT"); got == "" {
		t.Error("run.sh ends and does no job")
	}
}

func TestTheCredentialGoesInItsVariableAlone(t *testing.T) {
	var log bytes.Buffer
	o := theImage
	o.Folder = stage(t, "run.sh")
	o.Runner = []string{o.Folder + "/run.sh", "--once"}
	command := runner(o, theRunner, marked, &log)
	want := fmt.Sprintf("%q true\n%q\n", []string{"--once"}, []string{
		"ACTIONS_RUNNER_PRINT_LOG_TO_STDOUT=1", "OF_THE_IMAGE=1", "PATH=/of/the/image",
		"HOME=/home/runner", "USER=runner", "LOGNAME=runner", "RUNNER_MANUALLY_TRAP_SIG=1", "RUNNER_ALLOW_RUNASROOT=1",
	})
	command.SysProcAttr = nil // Only root makes another user of a program.
	if err := command.Run(); err != nil {
		t.Fatal(err)
	}
	if log.String() != want {
		t.Errorf("it was given %s, and not %s", &log, want)
	}
	if shown := command.String(); strings.Contains(shown, marked) {
		t.Errorf("a list of programs shows %q", shown)
	}
	// A runner that does not start is an error, and it goes to the log.
	for name, secret := range map[string]string{"/none.sh": marked, "/run.sh": marked + "\x00"} {
		o.Runner[0] = o.Folder + name
		command := runner(o, theRunner, secret, &log)
		command.SysProcAttr = nil
		if err := command.Run(); err == nil || strings.Contains(err.Error(), marked) {
			t.Errorf("%s gives %v", name, err)
		}
	}
}

func TestTheVersionIsAskedWithNoLogAroundIt(t *testing.T) {
	var said last
	command := versionCommand(t.Context(), theImage, theRunner, &said)
	if want := []string{theImage.Listener, "--version"}; !slices.Equal(command.Args, want) {
		t.Errorf("it is asked by %q, and not %q", command.Args, want)
	}
	if got := variable(command.Env, "ACTIONS_RUNNER_PRINT_LOG_TO_STDOUT"); got != "" {
		t.Errorf("the runner is told %q", got)
	}
	if command.Stdout != &said || command.Stderr != &said {
		t.Error("a part of what it says is not read")
	}
}

func TestTheQuestionOfTheVersionEndsWithItsContext(t *testing.T) {
	o := theImage
	o.Folder = stage(t, "Runner.Listener")
	o.Listener = o.Folder + "/Runner.Listener"
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	command := versionCommand(ctx, o, theRunner, io.Discard)
	command.SysProcAttr = nil // Only root makes another user of a program.
	if err := command.Run(); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
}

func TestWhyARunnerSaysNoVersionIsNamed(t *testing.T) {
	for _, test := range []struct {
		name, said string
		ended      error
		want       string
	}{
		{"it says nothing", "", nil, `it says none: ""`},
		{"it leaves a program and says nothing", "", exec.ErrWaitDelay, `it says none: ""`},
		{"it does not start", "2.339.1\nProcess terminated.\n No ICU package.\n", errors.New("exit status 134"), `exit status 134: "2.339.1 Process terminated. No ICU package."`},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := ask(t.Context(), time.Hour, func(_ context.Context, said io.Writer) error {
				_, err := io.WriteString(said, test.said)
				return cmp.Or(err, test.ended)
			})
			if got != "" || err == nil || err.Error() != "the version of the runner: "+test.want {
				t.Errorf("%q, %v", got, err)
			}
		})
	}
}

func TestARunnerThatSaysNoVersionIsGivenUp(t *testing.T) {
	stopped, later := errors.New("stopped"), errors.New("another limit, which is later")
	for _, test := range []struct {
		name  string
		stop  time.Duration
		after time.Duration
		want  string
	}{
		{"by its limit", time.Hour, time.Minute, `the version of the runner: it had 1m0s: "it starts"`},
		{"by a stop", time.Second, time.Second, `the version of the runner: stopped: "it starts"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				limit, cancel := context.WithTimeoutCause(t.Context(), 30*time.Minute, later)
				defer cancel()
				ctx, stop := context.WithCancelCause(limit)
				defer stop(nil)
				time.AfterFunc(test.stop, func() { stop(stopped) })
				begun := time.Now()
				got, err := ask(ctx, time.Minute, func(ctx context.Context, said io.Writer) error {
					fmt.Fprintln(said, "it starts")
					<-ctx.Done()
					return errors.New("signal: killed")
				})
				if after := time.Since(begun); after != test.after || got != "" || err == nil || err.Error() != test.want {
					t.Errorf("after %v: %q, %v", after, got, err)
				}
			})
		})
	}
}

// TestTheVersionIsReadAfterALog, which GitHub's runner also writes when the file
// .env of its folder asks for it. With no version, the error has only a part of it.
func TestTheVersionIsReadAfterALog(t *testing.T) {
	log := strings.Repeat("a line of its log\n", 500)
	for said, want := range map[string]string{log + theVersion + "\n[INFO Listener] end\n": theVersion, log: ""} {
		got, err := ask(t.Context(), time.Hour, func(_ context.Context, to io.Writer) error {
			// It fails when less is taken than what is given.
			_, err := io.Copy(to, strings.NewReader(said))
			return err
		})
		if got != want || (err == nil) != (want != "") || err != nil && len(err.Error()) > 2*kept {
			t.Errorf("of %d bytes it reads %q, %v", len(said), got, err)
		}
	}
}

// TestAProgramThatTheRunnerLeftHoldsNoAnswer: it has the pipe of the answer long
// after the runner ended. The runner ends once its answer was read, so no machine
// is too slow to read it.
func TestAProgramThatTheRunnerLeftHoldsNoAnswer(t *testing.T) {
	o := theImage
	o.Folder = stage(t, "Runner.Listener")
	o.Listener = o.Folder + "/Runner.Listener"
	o.Variables = []string{"ACT=answer and leave"}
	got, err := ask(t.Context(), time.Hour, func(ctx context.Context, said io.Writer) error {
		read := &reading{to: said}
		command := versionCommand(ctx, o, theRunner, read)
		command.SysProcAttr = nil // Only root makes another user of a program.
		if command.WaitDelay != time.Second {
			return fmt.Errorf("its pipe is waited for %v", command.WaitDelay)
		}
		var err error
		if read.input, err = command.StdinPipe(); err != nil {
			return err
		}
		return command.Run()
	})
	if got != theVersion || err != nil {
		t.Errorf("%q, %v", got, err)
	}
}

// reading passes on what a program says, and then ends the input of the program.
type reading struct {
	to    io.Writer
	input io.Closer
}

func (r *reading) Write(text []byte) (int, error) {
	defer func() { _ = r.input.Close() }() // It is closed already but for the first time.
	return r.to.Write(text)
}

// theVersion is what the runner says when it is asked for its version.
const theVersion = "2.339.1"

// listener is the program of GitHub's runner that says its version.
func listener(act string) int {
	switch act {
	case "answer and leave":
		fmt.Println(theVersion)
		child := exec.Command(os.Args[0])
		child.Env, child.Stderr = []string{"ACT=hold"}, os.Stderr
		if err := child.Start(); err != nil {
			panic(err)
		}
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			panic(err)
		}
	case "hold":
		write("")
	}
	return 0
}

// runOnce is the program that GitHub's runner is started by. It says all that it
// was given, but for its credential: of that one, whether it is the marked one.
func runOnce(act string) int {
	if act != "" {
		return work(act)
	}
	given := os.Getenv("ACTIONS_RUNNER_INPUT_JITCONFIG") == marked
	if err := os.Unsetenv(CredentialName); err != nil {
		panic(err)
	}
	fmt.Printf("%q %t\n", os.Args[1:], given)
	fmt.Fprintf(os.Stderr, "%q\n", os.Environ())
	return 0
}

func TestTheRunnersVersionIsRead(t *testing.T) {
	for _, test := range []struct{ name, said, want string }{
		{"alone", "2.339.1\n", "2.339.1"},
		{"with a line of Windows", "2.339.1\r\n", "2.339.1"},
		{"among its log", "[INFO Listener] Version: 2.1.0\n2.339.1\n[INFO Listener] end\n", "2.339.1"},
		{"only inside its log", "[INFO Listener] Version: 2.339.1\n", ""},
		{"nothing", "", ""},
	} {
		if got := readVersion([]byte(test.said)); got != test.want {
			t.Errorf("%s: %q", test.name, got)
		}
	}
}
