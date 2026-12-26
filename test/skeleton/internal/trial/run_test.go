// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/machine"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

// programs are those that a trial asks.
var programs = []string{"docker", "ip", "systemctl"}

func put(t *testing.T, folder, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestMain lets the program of the tests be each of them, when it is started by
// that name.
func TestMain(m *testing.M) {
	if slices.Contains(programs, filepath.Base(os.Args[0])) {
		if err := docker(os.Getenv("TRIAL_TEST_DOCKER"), os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// refused is the answer to what ends with an error.
const refused = "refused"

// docker keeps what it is asked, and answers by the last word of it, which may be
// the name of a container, or else by the first.
func docker(folder string, arguments []string) error {
	asked, err := os.OpenFile(filepath.Join(folder, "asked"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(asked, strings.Join(arguments, " ")); err != nil {
		return err
	}
	if err := asked.Close(); err != nil {
		return err
	}
	text, err := os.ReadFile(filepath.Join(folder, "answers"))
	if err != nil {
		return err
	}
	answers := make(map[string]string)
	if err := json.Unmarshal(text, &answers); err != nil {
		return err
	}
	answer, named := answers[arguments[len(arguments)-1]]
	if !named || answers[arguments[0]] == refused {
		answer = answers[arguments[0]]
	}
	if answer == refused {
		return errors.New("it was refused")
	}
	fmt.Println(answer)
	return nil
}

// stage is a trial with a docker that gives the answers, and what that docker
// was asked.
func stage(t *testing.T, answers map[string]string) (*Trial, func() []string) {
	t.Helper()
	folder, output := t.TempDir(), t.TempDir()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range programs {
		if err := os.Symlink(program, filepath.Join(folder, name)); err != nil {
			t.Fatal(err)
		}
	}
	answer(t, folder, answers)
	t.Setenv("PATH", folder)
	t.Setenv("TRIAL_TEST_DOCKER", folder)
	t.Setenv("GORACE", "atexit_sleep_ms=0") // Each docker would end a second later.
	one := &Trial{Machine: machine.Machine{Log: io.Discard}, Output: output}
	if one.lines, err = result.Create(filepath.Join(output, ResultFile)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = one.lines.Close() }) // Each line was made sure of.
	return one, func() []string {
		text, err := os.ReadFile(filepath.Join(folder, "asked"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(text)), "\n")
	}
}

// answer gives the docker of a stage its answers, in the place of those it had.
func answer(t *testing.T, folder string, answers map[string]string) {
	t.Helper()
	text, err := json.Marshal(answers)
	if err != nil {
		t.Fatal(err)
	}
	put(t, folder, "answers", string(text))
}

// begun is a job whose journal holds some events, and whose time is long.
func begun(t *testing.T, one *Trial, events ...controller.Event) *running {
	t.Helper()
	path := filepath.Join(t.TempDir(), controller.JournalName)
	journal, _, err := controller.OpenJournal(path, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if err := journal.Write(event); err != nil {
			t.Fatal(err)
		}
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(one.Output, "job"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &running{trial: one, name: "job", journal: path, lane: t.TempDir(), deadline: time.Now().Add(time.Minute), logs: func() {}}
}

func TestNothingMoreIsWaitedForFromAJobThatIsDone(t *testing.T) {
	one, _ := stage(t, map[string]string{"inspect": "0"})
	r := begun(t, one, controller.Event{What: controller.Failed, Detail: "the gateway fell"},
		controller.Event{What: controller.Removed}, controller.Event{What: controller.Done})
	began := time.Now()
	err := r.well(t.Context())
	if err == nil || !strings.Contains(err.Error(), "the gateway fell") {
		t.Errorf("%v", err)
	}
	if took := time.Since(began); took > 30*time.Second {
		t.Errorf("it was waited for during %s", took)
	}
}

func TestTheLogsOfAJobAreKeptUntilItsEnd(t *testing.T) {
	one, _ := stage(t, map[string]string{"inspect": "a-container", "logs": "a line"})
	if err := os.Mkdir(filepath.Join(one.Output, "job"), 0o755); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		end := one.keepLogs(t.Context(), "job")
		if end(); time.Since(began) != lingerTime {
			t.Errorf("the logs went on for %s after the end", time.Since(began))
		}
	})
	// A container that is there is read again each half of a second.
	for _, part := range []string{"capsule", "gateway", "controller"} {
		text, err := os.ReadFile(filepath.Join(one.Output, "job", part+".log"))
		if err != nil || strings.Count(string(text), "a line") < 4 {
			t.Errorf("the log of the %s holds %q, %v", part, text, err)
		}
	}
}

func TestWhatIsLeftIsJudgedWhenSomebodyToldIt(t *testing.T) {
	removed, done := controller.Event{What: controller.Removed}, controller.Event{What: controller.Done}
	for _, test := range []struct {
		name   string
		jobs   [][]controller.Event
		ps     string
		answer string
		says   string
	}{
		{"all was taken away", [][]controller.Event{{removed, done}, {removed, done}}, "", result.Yes, "2 jobs"},
		{"a network is left", [][]controller.Event{{removed, done}, {{What: controller.Removed, Left: []string{"network one"}}, done}}, "", result.No, "network one"},
		{"it could not be taken away", [][]controller.Event{{{What: controller.Removed, Detail: "it is in use"}, done}}, "", result.No, "it is in use"},
		{"a container is there all the same", [][]controller.Event{{removed, done}}, "a-container", result.No, "a-container"},
		{"a controller fell before it told", [][]controller.Event{{removed, done}, {{What: controller.Began}}}, "", result.Unjudged, "job"},
		{"no job came to its end", nil, "", result.Unjudged, "no job"},
	} {
		t.Run(test.name, func(t *testing.T) {
			// A controller that is not done fell three times.
			one, _ := stage(t, map[string]string{"inspect": "3", "ps": test.ps})
			began := time.Now()
			for _, events := range test.jobs {
				_, done := controller.Find(events, controller.Done)
				if _, err := begun(t, one, events...).finish(t.Context()); (err == nil) != done {
					t.Errorf("a job whose controller told %+v ended with %v", events, err)
				}
			}
			if took := time.Since(began); took > 30*time.Second {
				t.Errorf("a controller that falls was waited for during %s", took)
			}
			if err := one.nothing(); err != nil {
				t.Fatal(err)
			}
			lines, err := result.Read[result.Line](filepath.Join(one.Output, ResultFile))
			if err != nil || len(lines) != 1 {
				t.Fatalf("%+v, %v", lines, err)
			}
			if lines[0].Answer != test.answer || !strings.Contains(lines[0].Detail, test.says) {
				t.Errorf("%+v", lines[0])
			}
		})
	}
}

func TestTheFirstReadingComesAfterAContainerOnANetworkOfTheSameKind(t *testing.T) {
	one, asked := stage(t, map[string]string{ownImage: refused})
	if err := one.jobs(t.Context()); err == nil {
		t.Error("no controller started, and nobody says so")
	}
	got := asked()
	if len(got) < 4 || got[3] != "-oneline link show" { // The first that a reading asks, of `ip`.
		t.Fatalf("%q", got)
	}
	name := strings.TrimPrefix(got[2], "network rm ")
	if !strings.HasPrefix(got[0], "network create ") || !strings.Contains(got[0], "enable_icc=false") || !strings.HasSuffix(got[0], " "+name) ||
		!strings.HasPrefix(got[1], "run --rm ") || !strings.Contains(got[1], " --network "+name+" ") {
		t.Errorf("%q", got)
	}
}

func TestTheJobsAreAskedOnAMachineThatWasNotRead(t *testing.T) {
	one, asked := stage(t, map[string]string{ownImage: refused}) // It has no `iptables-save`, which reads the machine.
	if err := one.jobs(t.Context()); err == nil {
		t.Error("no controller started, and nobody says so")
	}
	if !slices.ContainsFunc(asked(), func(command string) bool {
		return strings.HasPrefix(command, "run ") && strings.HasSuffix(command, " "+ownImage)
	}) {
		t.Errorf("no job was started: %q", asked())
	}
	lines, err := result.Read[result.Line](filepath.Join(one.Output, ResultFile))
	at := slices.IndexFunc(lines, func(line result.Line) bool { return line.Name == result.HostState })
	if err != nil || at < 0 || lines[at].Answer != result.Unjudged || !strings.Contains(lines[at].Detail, `"iptables-save"`) {
		t.Errorf("%+v, %v", lines, err)
	}
}

func TestABuildFindsWhatItBeginsFromOnTheMachine(t *testing.T) {
	one, asked := stage(t, nil)
	one.Image = t.TempDir()
	put(t, one.Image, "Dockerfile", "# The base.\nFROM base:1@sha256:0\nCOPY a /\n")
	if err := one.images(t.Context()); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, command := range asked() {
		kind, rest, _ := strings.Cut(command, " ")
		if kind == "pull" {
			kind = rest
		}
		kinds = append(kinds, kind)
	}
	if want := []string{"--quiet base:1@sha256:0", "--quiet " + runnerImage, "build"}; !slices.Equal(kinds, want) {
		t.Errorf("it was asked for %q", asked())
	}
	put(t, one.Image, "Dockerfile", "COPY a /\n")
	if err := one.images(t.Context()); err == nil {
		t.Error("a file that begins from nothing was built")
	}
}
