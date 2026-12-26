// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package machine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestTheTrialRunsOnAThrowawayMachineAlone(t *testing.T) {
	for _, environment := range []map[string]string{
		{},
		{"GITHUB_ACTIONS": "true"},
		{"RUNNER_ENVIRONMENT": "github-hosted"},
		{"GITHUB_ACTIONS": "true", "RUNNER_ENVIRONMENT": "self-hosted"},
	} {
		if err := Allowed(func(name string) string { return environment[name] }); err == nil || !strings.Contains(err.Error(), "throws away") {
			t.Errorf("%v: %v", environment, err)
		}
	}
}

func TestTheEngineIsAskedForByTheSystemOfTheMachine(t *testing.T) {
	const noble = "PRETTY_NAME=\"Ubuntu 24.04.5 LTS\"\nNAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nVERSION_CODENAME=noble\nID=ubuntu\n"
	system, err := ReadSystem(noble)
	if err != nil {
		t.Fatal(err)
	}
	want := "5:" + EngineVersion + "-1~ubuntu.24.04~noble"
	if got := system.packages(); !slices.Equal(got, []string{"docker-ce=" + want, "docker-ce-cli=" + want}) {
		t.Errorf("%q", got)
	}
	for name, text := range map[string]string{
		"another system": strings.Replace(noble, "ID=ubuntu", "ID=debian", 1),
		"no version":     strings.Replace(noble, "VERSION_ID", "OTHER", 1),
		"nothing":        "",
	} {
		if system, err := ReadSystem(text); err == nil {
			t.Errorf("%s was read as %+v", name, system)
		}
	}
}

// wire answers a request with no network.
type wire func(*http.Request) (*http.Response, error)

func (w wire) RoundTrip(r *http.Request) (*http.Response, error) { return w(r) }

func TestAKeyThatIsNotKnownIsNotTrusted(t *testing.T) {
	sum := sha256.Sum256([]byte("a key"))
	for name, test := range map[string]struct {
		busy  int // how many answers come before the key
		sum   string
		taken bool
	}{
		"the known one":      {0, hex.EncodeToString(sum[:]), true},
		"from a busy server": {2, hex.EncodeToString(sum[:]), true},
		"another one":        {0, keySum, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				left := test.busy
				client := &http.Client{Transport: wire(func(*http.Request) (*http.Response, error) {
					code, text := http.StatusOK, "a key"
					if left > 0 {
						code, text = http.StatusServiceUnavailable, "not now"
					}
					left--
					return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(text))}, nil
				})}
				key, err := Machine{Log: io.Discard}.fetchKey(t.Context(), client, "http://example.test/", test.sum)
				if (err == nil) != test.taken || test.taken && string(key) != "a key" {
					t.Errorf("%q, %v", key, err)
				}
			})
		})
	}
}

func TestTheFirstReadingIsOfAMachineAtRest(t *testing.T) {
	for name, test := range map[string]struct {
		says func(after time.Duration) (string, error)
		want string
	}{
		"it rests": {func(time.Duration) (string, error) { return "a", nil }, "a"},
		"a bridge goes down late": {func(after time.Duration) (string, error) {
			if after < time.Second {
				return "up", nil
			}
			return "down", nil
		}, "down"},
		"it rests an hour later": {func(after time.Duration) (string, error) { return min(after, time.Hour).String(), nil }, ""},
		"a later reading fails": {func(after time.Duration) (string, error) {
			if after > 0 {
				return "", errors.New("ip ended with 1")
			}
			return "a", nil
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				got, err := atRest(t.Context(), func(context.Context) (State, error) {
					one, err := test.says(time.Since(began))
					return State{one}, err
				})
				if test.want == "" {
					if err == nil {
						t.Errorf("it took %q", got)
					}
				} else if err != nil || !slices.Equal(got, State{test.want}) {
					t.Errorf("%q, %v", got, err)
				}
			})
		})
	}
}

func TestWhatMovesByItselfIsNoChange(t *testing.T) {
	before := State(still("rules", ":INPUT ACCEPT [12:720]\n# at 10:00\n\ncounter packets 3 bytes 90 accept\nvalid_lft 86000sec\n"))
	after := State(still("rules", ":INPUT ACCEPT [13:800]\n# at 10:05\ncounter packets 4 bytes 99 accept\n  valid_lft 85000sec\n"))
	if changes := Changes(before, after); len(changes) > 0 || len(before) != 3 {
		t.Errorf("%q of %d lines", changes, len(before))
	}
	if changes := Changes(before, still("others", ":INPUT ACCEPT [12:720]\n")); len(changes) == 0 {
		t.Error("the lines of another program are the same")
	}
}

func TestAChangeIsTold(t *testing.T) {
	before := State{"a", "b", "b"}
	for _, test := range []struct {
		name  string
		after State
		want  []string
	}{
		{"none", State{"a", "b", "b"}, nil},
		{"a line went", State{"a", "b"}, []string{"- b"}},
		{"a line came", State{"a", "b", "b", "a"}, []string{"+ a"}},
		{"a line is another", State{"a", "b", "c"}, []string{"- b", "+ c"}},
		{"the order is another", State{"b", "a", "b"}, []string{"the same lines, in another order"}},
	} {
		if got := Changes(before, test.after); !slices.Equal(got, test.want) {
			t.Errorf("%s: %q", test.name, got)
		}
	}
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTheSettingsAreRead(t *testing.T) {
	root := t.TempDir()
	if lines, err := readSettings(root); err == nil {
		t.Errorf("no setting is there, and it read %q", lines)
	}
	put(t, root+"/ipv4/ip_forward", "1\n")
	put(t, root+"/ipv4/tcp_rmem", "4096\t131072\t6291456\n")
	put(t, root+"/"+counted, "17\n")
	if lines, err := readSettings(root); err != nil || !slices.Equal(lines, []string{"ipv4/ip_forward: 1", "ipv4/tcp_rmem: 4096 131072 6291456"}) {
		t.Errorf("%q, %v", lines, err)
	}
}

func TestTheEmulatorsAreListed(t *testing.T) {
	root := t.TempDir()
	if names, err := Emulators(root + "/none"); err != nil || len(names) > 0 {
		t.Errorf("%q, %v", names, err)
	}
	for _, name := range []string{"register", "status", "qemu-aarch64"} {
		put(t, root+"/"+name, "")
	}
	if names, err := Emulators(root); err != nil || !slices.Equal(names, []string{"qemu-aarch64"}) {
		t.Errorf("%q, %v", names, err)
	}
}

func TestTheOtherSettingsOfTheEngineStay(t *testing.T) {
	for _, test := range []struct {
		name, text string
		others     int
		taken      bool
	}{
		{"there is no file", "", 0, true},
		{"an empty one", " \n", 0, true},
		{"one with settings", `{"exec-opts":["native.cgroupdriver=cgroupfs"],"cgroup-parent":"/actions_job","live-restore":false}`, 2, true},
		{"one that cannot be read", "{", 0, false},
	} {
		text, err := withLiveRestore([]byte(test.text), true)
		if (err == nil) != test.taken {
			t.Errorf("%s: %v", test.name, err)
		}
		if err != nil {
			continue
		}
		got := make(map[string]any)
		if err := json.Unmarshal(text, &got); err != nil {
			t.Fatal(err)
		}
		if got["live-restore"] != true || len(got) != test.others+1 {
			t.Errorf("%s: %s", test.name, text)
		}
	}
}

func TestAPullAloneIsTriedAgain(t *testing.T) {
	refuses, err := exec.LookPath("false")
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	if err := os.Symlink(refuses, filepath.Join(folder, "docker")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", folder)
	for command, tries := range map[string]int{"pull": 3, "build": 1, "inspect": 1} {
		synctest.Test(t, func(t *testing.T) {
			var log bytes.Buffer
			_, err := Machine{Log: &log}.Docker(t.Context(), command, "image")
			if asked := strings.Count(log.String(), "$ docker "+command+" image\n"); err == nil || asked != tries {
				t.Errorf("%s was asked %d times: %v", command, asked, err)
			}
		})
	}
}

func TestAStopEndsThePause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		began := time.Now()
		if err := Pause(ctx, time.Hour); !errors.Is(err, context.DeadlineExceeded) || time.Since(began) != time.Second {
			t.Errorf("it ended after %s: %v", time.Since(began), err)
		}
	})
}

func TestAProgramThatFailsSaysWhy(t *testing.T) {
	var log bytes.Buffer
	m := Machine{Log: &log}
	if out, err := m.Do(t.Context(), "go", "env", "GOOS"); err != nil || strings.TrimSpace(out) == "" {
		t.Errorf("%q, %v", out, err)
	}
	if _, err := m.Do(t.Context(), "go", "no-such-verb"); err == nil || !strings.Contains(err.Error(), "no-such-verb") {
		t.Errorf("the error is %v", err)
	}
	if !strings.Contains(log.String(), "$ go env GOOS") {
		t.Errorf("the log is %q", log.String())
	}
}
