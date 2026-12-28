// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

const (
	noble = "PRETTY_NAME=\"Ubuntu 24.04.5 LTS\"\nNAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nVERSION_CODENAME=noble\nID=ubuntu\nID_LIKE=debian\n"
	swap  = "Filename\t\t\t\tType\t\tSize\t\tUsed\t\tPriority\n/swapfile                               file\t\t3145724\t\t0\t\t-2\n"

	onOverlay = "29.10.1-overlay2-none-24.04-amd64"

	version = "docker version --format {{json .}}"
	info    = "docker info --format {{json .}}"
)

// tried is a machine as GitHub gives it, whose programs only tell how they were
// called. An answer to a call is what the program does then.
type tried struct {
	machine
	calls   []string
	answers map[string]func(ctx context.Context, out io.Writer) error
	log     strings.Builder
}

// githubs gives a machine whose engine is the one of a name, once it is installed.
func githubs(t *testing.T, name string) *tried {
	t.Helper()
	of := strings.Split(name, "-")
	driver := `"Driver":"overlay2"`
	if of[1] == "containerd" {
		driver = `"Driver":"overlayfs","DriverStatus":[["driver-type","io.containerd.snapshotter.v1"]]`
	}
	says := func(format string, args ...any) func(context.Context, io.Writer) error {
		return func(_ context.Context, out io.Writer) error {
			_, err := fmt.Fprintf(out, format, args...)
			return err
		}
	}
	m := &tried{answers: map[string]func(context.Context, io.Writer) error{
		version: says(`{"Server":{"Version":%q,"Arch":%q,"Components":[{"Name":"containerd","Version":"v2.4.3"}]}}`, of[0], of[4]),
		info:    says(`{%s,"OSVersion":%q,"CgroupVersion":"2","CgroupDriver":"systemd"}`, driver, of[3]),
	}}
	hosted := map[string]string{"GITHUB_ACTIONS": "true", "RUNNER_ENVIRONMENT": "github-hosted"}
	m.machine = machine{root: t.TempDir(), system: "linux", variable: func(name string) string { return hosted[name] }, log: &m.log,
		key: func(context.Context) ([]byte, error) { return []byte("the key"), nil },
		start: func(ctx context.Context, out, _ io.Writer, name string, args ...string) error {
			line := name + " " + strings.Join(args, " ")
			m.calls = append(m.calls, line)
			for call, answer := range m.answers {
				if strings.Contains(line, call) {
					return answer(ctx, out)
				}
			}
			return nil
		}}
	m.put(t, "/etc/os-release", noble)
	m.put(t, swaps, swap)
	m.put(t, settingsFile, `{"exec-opts":["native.cgroupdriver=cgroupfs"],"cgroup-parent":"/of_the_machine"}`)
	return m
}

func (m *tried) put(t *testing.T, path, text string) {
	t.Helper()
	if err := m.write(path, []byte(text)); err != nil {
		t.Fatal(err)
	}
}

func (m *tried) file(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(m.root, path))
	if err != nil {
		t.Error(err)
	}
	return string(text)
}

// times is how often a call that has these words was made.
func (m *tried) times(words string) (count int) {
	for _, call := range m.calls {
		if strings.Contains(call, words) {
			count++
		}
	}
	return count
}

func TestAnEngineThatIsNotTheOneOfItsNameFails(t *testing.T) {
	m := githubs(t, onOverlay)
	m.answers[info] = githubs(t, "29.10.1-containerd-none-24.04-amd64").answers[info]
	code := m.run(t.Context(), []string{onOverlay}, io.Discard)
	if said := m.log.String(); code != differs || !strings.Contains(said, `the image store is "containerd", and the name says "overlay2"`) {
		t.Errorf("it ended with %d and said %s", code, said)
	}
}

// TestOnlyAMachineOfGitHubIsChanged: anywhere else it would take the engine of
// somebody away, with all that it runs.
func TestOnlyAMachineOfGitHubIsChanged(t *testing.T) {
	for name, change := range map[string]func(*tried){
		"the computer of a person": func(m *tried) { m.variable = func(string) string { return "" } },
		"a machine of ours": func(m *tried) {
			m.variable = func(name string) string {
				return map[string]string{"GITHUB_ACTIONS": "true", "RUNNER_ENVIRONMENT": "self-hosted"}[name]
			}
		},
		"a user that is not root": func(m *tried) { m.user = 1001 },
	} {
		m := githubs(t, onOverlay)
		change(m)
		before := m.file(t, settingsFile)
		code := m.run(t.Context(), []string{onOverlay}, io.Discard)
		if code != stopped || len(m.calls) > 0 || m.file(t, settingsFile) != before {
			t.Errorf("%s: it ended with %d after %q", name, code, m.calls)
		}
	}
}

// TestOnlyWhatComesFromOutsideIsTriedAgain: a second try of the rest would hide
// why the first one failed.
func TestOnlyWhatComesFromOutsideIsTriedAgain(t *testing.T) {
	for _, test := range []struct {
		call                string
		fails, called, code int
	}{
		{"update", 1, 1, agrees}, // another repository of the machine may have failed it
		{"--download-only", 2, 3, agrees},
		{"--download-only", 9, 3, stopped},
		{"--no-download", 1, 1, stopped},
		{"restart", 1, 1, stopped},
	} {
		synctest.Test(t, func(t *testing.T) {
			m, failed := githubs(t, onOverlay), 0
			m.answers[test.call] = func(context.Context, io.Writer) error {
				if failed++; failed <= test.fails {
					return errors.New("it broke")
				}
				return nil
			}
			code := m.run(t.Context(), []string{onOverlay}, io.Discard)
			if times := m.times(test.call); code != test.code || times != test.called || code == stopped && !strings.Contains(m.log.String(), "it broke") {
				t.Errorf("after %d failures of %s it ended with %d after %d calls, and said %s", test.fails, test.call, code, times, m.log.String())
			}
			// The reason is in the journal alone, and nobody can read it once the machine is gone.
			if test.call == "restart" && m.times("journalctl --unit=docker.service") != 1 {
				t.Errorf("an engine that does not start does not say why: %q", m.calls)
			}
		})
	}
}

// TestAnotherKeyIsRefused: apt installs what the key signs.
func TestAnotherKeyIsRefused(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "a key") // the one who asks tells what he got
	}))
	defer server.Close()
	if key, err := fetch(t.Context(), server.URL, fmt.Sprintf("%x", sha256.Sum256([]byte("a key")))); err != nil || string(key) != "a key" {
		t.Errorf("the known one gives %q, %v", key, err)
	}
	if key, err := fetch(t.Context(), server.URL, keySum); err == nil {
		t.Errorf("%q is trusted", key)
	}
}
