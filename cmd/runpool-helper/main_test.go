// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// TestMain stands for the program when a test starts it by its name.
func TestMain(m *testing.M) {
	switch os.Args[0] {
	case "runpool-helper":
		fmt.Fprintln(os.Stderr, os.Getpid(), len(os.Environ()))
		main()
		os.Exit(1) // It has ended already, and no test may start from here.
	case "runpool-helper with a life of a test":
		// It does not start again, so that its life is the one of the test.
		os.Exit(run(os.Args[1:], func(string, []string, []string) error { return nil }, map[string]life{"capsule": &waits{}}))
	}
	os.Exit(m.Run())
}

// waits is a capsule that says why it was told to stop, and keeps why it was
// refused.
type waits struct{ refused error }

func (w *waits) Refuse(why error) int {
	w.refused = why
	return 1
}

func (*waits) Run(ctx context.Context) int {
	fmt.Println("it lives")
	<-ctx.Done()
	fmt.Println(context.Cause(ctx))
	return 7
}

func program(t *testing.T, name string, arguments ...string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), self)
	command.Args = append([]string{name}, arguments...)
	command.Env = []string{"GORACE=atexit_sleep_ms=0"}
	return command
}

// TestTheHelperStartsAgainInItsOwnProcess: it is PID 1 of a container, and what
// it says has to go where it went.
func TestTheHelperStartsAgainInItsOwnProcess(t *testing.T) {
	command := program(t, "runpool-helper", "none")
	var words, log strings.Builder
	command.Stdout, command.Stderr = &words, &log
	err := command.Run()
	pid := command.Process.Pid
	want := fmt.Sprintf("%d 1\n%d 0\nrunpool-helper: "+usage+"\n", pid, pid)
	if log.String() != want {
		t.Errorf("it began and logged %q, and not %q", &log, want)
	}
	if words.String() != `{"word":"failed","why":"`+usage+`"}`+"\n" {
		t.Errorf("it says %q", &words)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 79 {
		t.Errorf("it ends with %v", err)
	}
}

// TestEachWordStartsItsOwnLife, seen by what each one says of an input with no policy: a
// gateway says it to the controller too, and a renewal has no word for it.
func TestEachWordStartsItsOwnLife(t *testing.T) {
	const why = "the policy did not come whole: EOF after 0 bytes"
	for name, said := range map[string]string{"gateway": `{"word":"failed","why":"` + why + `"}` + "\n", "policy": ""} {
		command := program(t, "runpool-helper", name)
		var words, log strings.Builder
		command.Stdout, command.Stderr = &words, &log
		err := command.Run()
		if words.String() != said || !strings.HasSuffix(log.String(), "runpool-helper: "+why+"\n") {
			t.Errorf("%s says %q and logs %q", name, &words, &log)
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Errorf("%s ends with %v", name, err)
		}
	}
}

// TestNoCapsuleLivesWithTheVariablesOfItsImage: one that cannot start again with
// none says so.
func TestNoCapsuleLivesWithTheVariablesOfItsImage(t *testing.T) {
	t.Setenv("OF_THE_IMAGE", "1")
	refused := errors.New("refused")
	capsule := &waits{}
	code := run(nil, func(string, []string, []string) error { return refused }, map[string]life{"capsule": capsule})
	if code != 1 || !errors.Is(capsule.refused, refused) {
		t.Errorf("it ends with %d, %v", code, capsule.refused)
	}
}

func TestAStopReachesTheCapsule(t *testing.T) {
	for _, stop := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		command := program(t, "runpool-helper with a life of a test", "capsule")
		output, err := command.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		lines := bufio.NewReader(output)
		if line, err := lines.ReadString('\n'); line != "it lives\n" {
			t.Fatalf("it says %q, %v", line, err)
		}
		if err := command.Process.Signal(stop); err != nil {
			t.Fatal(err)
		}
		rest, err := io.ReadAll(lines)
		if err != nil || !strings.HasPrefix(string(rest), stop.String()) {
			t.Errorf("after a stop by %v it says %q, %v", stop, rest, err)
		}
		var exit *exec.ExitError
		if err := command.Wait(); !errors.As(err, &exit) || exit.ExitCode() != 7 {
			t.Errorf("after a stop by %v it ends with %v", stop, err)
		}
	}
}

// TestTheHelperLinksTheStandardLibraryAlone: it runs beside steps that nobody
// trusts, and what it links is what they find there.
func TestTheHelperLinksTheStandardLibraryAlone(t *testing.T) {
	list := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".")
	list.Env = append(os.Environ(), "GOOS=linux", "CGO_ENABLED=0")
	out, err := list.Output()
	if err != nil {
		t.Fatal(err)
	}
	const module = "github.com/rhobuild/runpool/v2"
	want := []string{module + "/cmd/runpool-helper", module + "/internal/egress", module + "/internal/gateway", module + "/internal/helper", module + "/internal/helper/protocol", module + "/internal/secret"}
	got := strings.Fields(string(out))
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("it links %q, and not %q", got, want)
	}
}
