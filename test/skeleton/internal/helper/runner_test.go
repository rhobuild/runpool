// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/order"
)

func TestTheCredentialIsOneWholeLine(t *testing.T) {
	for _, test := range []struct{ name, input, want string }{
		{"a line", "word\n", "word"},
		{"a line and more", "word\nmore\n", "word"},
		{"a line with no end", "word", ""},
		{"an empty line", "\n", ""},
		{"nothing", "", ""},
		{"too long", strings.Repeat("x", maxCredential) + "\n", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := credential(t.Context(), strings.NewReader(test.input))
			if got != test.want || (err == nil) != (test.want != "") {
				t.Errorf("%d bytes, %v", len(got), err)
			}
			if err != nil && strings.Contains(err.Error(), "word") {
				t.Errorf("the error tells the credential: %v", err)
			}
		})
	}
}

func TestACapsuleDoesNotWaitForEver(t *testing.T) {
	for _, test := range []struct {
		name string
		told bool
		end  time.Duration
	}{
		{"nobody comes", false, time.Minute},
		{"it is told to end", true, 5 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				in, giver := io.Pipe()
				defer func() { _ = giver.Close() }() // It ends the reader that is left.
				stop := make(chan os.Signal, 1)
				if test.told {
					time.AfterFunc(test.end, func() { stop <- os.Interrupt })
				}
				began := time.Now()
				_, err := Capsule{In: in}.wait(t.Context(), time.Minute, stop)
				if err == nil || time.Since(began) != test.end {
					t.Errorf("it ended after %s with %v", time.Since(began), err)
				}
			})
		})
	}
}

func TestTheRunnersVersionIsRead(t *testing.T) {
	for _, test := range []struct{ name, said, want string }{
		{"alone", "2.339.1\n", "2.339.1"},
		{"with a line of Windows", "2.339.1\r\n", "2.339.1"},
		{"among its log", "[INFO Listener] Version: 2.1.0\n2.339.1\n[INFO Listener] end\n", "2.339.1"},
		{"only inside its log", "[INFO Listener] Version: 2.339.1\n", ""},
		{"nothing", "", ""},
	} {
		if got, err := readVersion([]byte(test.said)); got != test.want || (err == nil) != (test.want != "") {
			t.Errorf("%s: %q, %v", test.name, got, err)
		}
	}
}

var (
	image = order.Order{
		Folder: "/home/runner", Runner: []string{"/home/runner/run.sh", "--once"}, Listener: "/home/runner/bin/Runner.Listener",
		Variables: []string{"PATH=/usr/bin", "ACTIONS_RUNNER_PRINT_LOG_TO_STDOUT=1", "HOME=/root"},
	}
	runnerUser = identity{name: "runner", home: "/home/runner", user: 1001, group: 1001}
)

func TestTheVersionIsAskedWithTwoVariables(t *testing.T) {
	command := versionCommand(t.Context(), image, runnerUser)
	if want := []string{"PATH=/usr/bin", "HOME=/home/runner"}; !slices.Equal(command.Env, want) {
		t.Errorf("it is given %q", command.Env)
	}
}

func TestTheCredentialGoesInTheEnvironmentAlone(t *testing.T) {
	var words, log bytes.Buffer
	command := Capsule{Words: &words, Log: &log}.runner(image, runnerUser, "the credential")
	if strings.Contains(strings.Join(command.Args, " "), "the credential") {
		t.Errorf("its command line is %q", command.Args)
	}
	if told := words.String() + log.String(); strings.Contains(told, "the credential") {
		t.Errorf("it is told in %q", told)
	}
	if got := variable(command.Env, CredentialName); got != "the credential" {
		t.Errorf("it is given %q", got)
	}
	if got := variable(command.Env, "HOME"); got != "/home/runner" {
		t.Errorf("its home is %q", got)
	}
	// What a job writes is never a word of the helper.
	if command.Stdout != &log || command.Stderr != &log {
		t.Error("what the runner writes does not go to the log")
	}
}

func TestTheCodeOfNoRunnerIsNeverARunners(t *testing.T) {
	for given, want := range map[int]int{0: 0, 1: 1, 23: 23, order.NoRunner: 1, 137: 137} {
		if got := exitCode(given); got != want {
			t.Errorf("%d is told as %d", given, got)
		}
	}
}

func TestDockerIsWaitedFor(t *testing.T) {
	// The path of a socket has some 100 bytes at most, and the folder of a
	// test may take them all.
	folder, err := os.MkdirTemp("", "ping")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(folder) }) // The system clears it too.
	socket := folder + "/docker.sock"

	fell := make(chan error, 1)
	fell <- errors.New("it fell")
	if err := answers(t.Context(), socket, fell); err == nil || !strings.Contains(err.Error(), "it fell") {
		t.Errorf("a Docker that fell gives %v", err)
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if err := answers(ended, socket, nil); err == nil {
		t.Error("nobody listens, and it answers")
	}

	listener, err := new(net.ListenConfig).Listen(t.Context(), "unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if asked++; asked < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})}}
	server.Start()
	defer server.Close()
	if err := answers(t.Context(), socket, nil); err != nil || asked != 3 {
		t.Errorf("after %d questions: %v", asked, err)
	}
}
