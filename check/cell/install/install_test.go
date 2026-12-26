// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/test/workflow"
)

const (
	noble    = "PRETTY_NAME=\"Ubuntu 24.04.5 LTS\"\nNAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nVERSION_CODENAME=noble\nID=ubuntu\nID_LIKE=debian\n"
	resolute = "PRETTY_NAME=\"Ubuntu 26.04.1 LTS\"\nVERSION_ID=\"26.04\"\nVERSION_CODENAME=resolute\nID=ubuntu\n"

	onOverlay    = "29.10.1-overlay2-none-24.04-amd64"
	onContainerd = "29.10.2-containerd-none-26.04-arm64"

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

// githubs gives a machine with an Ubuntu and with an engine that is the one of a
// name, once it is installed.
func githubs(t *testing.T, release, name string) *tried {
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
	m.put(t, "/etc/os-release", release)
	m.put(t, swaps, someSwap)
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

func TestTheEngineIsInstalledByItsExactVersion(t *testing.T) {
	for _, test := range []struct {
		release, name, packages, list string
		settings                      map[string]any
	}{
		{noble, onOverlay, "docker-ce=5:29.10.1-1~ubuntu.24.04~noble docker-ce-cli=5:29.10.1-1~ubuntu.24.04~noble containerd.io=2.4.3-1~ubuntu.24.04~noble", "noble",
			map[string]any{"data-root": "/var/lib/docker-cell", "storage-driver": "overlay2", "features": map[string]any{"containerd-snapshotter": false}}},
		{resolute, onContainerd, "docker-ce=5:29.10.2-1~ubuntu.26.04~resolute docker-ce-cli=5:29.10.2-1~ubuntu.26.04~resolute containerd.io=2.4.3-1~ubuntu.26.04~resolute", "resolute",
			map[string]any{"data-root": "/var/lib/docker-cell", "features": map[string]any{"containerd-snapshotter": true}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := githubs(t, test.release, test.name)
			var out strings.Builder
			// The packages start the engine, so its settings are there before.
			settings := map[string]any{}
			m.answers["--no-download"] = func(context.Context, io.Writer) error {
				return json.Unmarshal([]byte(m.file(t, settingsFile)), &settings)
			}
			if code := m.run(t.Context(), []string{test.name}, &out); code != agrees {
				t.Fatalf("it ended with %d and said\n%s", code, m.log.String())
			}
			apt := "apt-get --quiet --yes --allow-downgrades --no-install-recommends "
			if want := []string{"apt-get --quiet update", apt + "--download-only install " + test.packages, apt + "--no-download install " + test.packages,
				"systemctl reset-failed docker.service", "systemctl restart docker.service", version, info}; !slices.Equal(m.calls, want) {
				t.Errorf("it ran\n\t%s\nwant\n\t%s", strings.Join(m.calls, "\n\t"), strings.Join(want, "\n\t"))
			}
			if !reflect.DeepEqual(settings, test.settings) {
				t.Errorf("the engine started with %v; want %v", settings, test.settings)
			}
			if key := m.file(t, keyFile); key != "the key" {
				t.Errorf("apt trusts the key %q", key)
			}
			want := "deb [arch=" + runtime.GOARCH + " signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu " + test.list + " stable\n"
			if list := m.file(t, listFile); list != want {
				t.Errorf("apt has the repository %q; want %q", list, want)
			}
			if !strings.Contains(out.String(), test.name) || !strings.Contains(out.String(), "containerd v2.4.3") {
				t.Errorf("it said %q", out.String())
			}
		})
	}
}

func TestAnEngineThatIsNotTheOneOfItsNameFails(t *testing.T) {
	m := githubs(t, noble, onOverlay)
	m.answers[info] = githubs(t, noble, "29.10.1-containerd-none-24.04-amd64").answers[info]
	var out strings.Builder
	code := m.run(t.Context(), []string{onOverlay}, &out)
	if said := m.log.String(); code != differs || !strings.Contains(said, `the image store is "containerd", and the name says "overlay2"`) {
		t.Errorf("it ended with %d and said %s", code, said)
	}
	if !strings.Contains(out.String(), "29.10.1-containerd-none-24.04-amd64") {
		t.Errorf("it said that the machine is %s", out.String())
	}
}

func TestOnlyAMachineOfGitHubIsChanged(t *testing.T) {
	for name, change := range map[string]func(*tried){
		"the computer of a person": func(m *tried) { m.variable = func(string) string { return "" } },
		"no word of who hosts it": func(m *tried) {
			m.variable = func(name string) string { return map[string]string{"GITHUB_ACTIONS": "true"}[name] }
		},
		"a machine of ours": func(m *tried) {
			m.variable = func(name string) string {
				return map[string]string{"GITHUB_ACTIONS": "true", "RUNNER_ENVIRONMENT": "self-hosted"}[name]
			}
		},
		"outside a job": func(m *tried) {
			m.variable = func(name string) string {
				return map[string]string{"RUNNER_ENVIRONMENT": "github-hosted"}[name]
			}
		},
		"a user that is not root": func(m *tried) { m.user = 1001 },
		"another system":          func(m *tried) { m.system = "darwin" },
	} {
		m := githubs(t, noble, onOverlay)
		change(m)
		before := m.file(t, settingsFile)
		code := m.run(t.Context(), []string{onOverlay}, io.Discard)
		if code != stopped || len(m.calls) > 0 || m.file(t, settingsFile) != before {
			t.Errorf("%s: it ended with %d after %q", name, code, m.calls)
		}
	}
}

func TestACallThatNamesNoMachineChangesNothing(t *testing.T) {
	for _, args := range [][]string{nil, {onOverlay, onContainerd}, {"29.10.1"}} {
		m := githubs(t, noble, onOverlay)
		if code := m.run(t.Context(), args, io.Discard); code != stopped || len(m.calls) > 0 || !strings.Contains(m.log.String(), onOverlay) {
			t.Errorf("%q ended with %d after %q and said %s", args, code, m.calls, m.log.String())
		}
	}
	for _, release := range []string{"", strings.Replace(noble, "ID=ubuntu", "ID=debian", 1), strings.Replace(noble, "VERSION_CODENAME", "OTHER", 1)} {
		m := githubs(t, release, onOverlay)
		if code := m.run(t.Context(), []string{onOverlay}, io.Discard); code != stopped || len(m.calls) > 0 {
			t.Errorf("with the system %q it ended with %d after %q", release, code, m.calls)
		}
	}
}

// TestOnlyWhatComesFromOutsideIsTriedAgain: a second try of the rest would hide
// why the first one failed.
func TestOnlyWhatComesFromOutsideIsTriedAgain(t *testing.T) {
	for _, test := range []struct {
		name, call    string
		fails, called int
		code          int
	}{
		{"an update that another repository fails", "update", 1, 1, agrees},
		{"a download that fails twice", "--download-only", 2, 3, agrees},
		{"a download that fails always", "--download-only", 9, 3, stopped},
		{"an installation", "--no-download", 1, 1, stopped},
		{"the service", "reset-failed", 1, 1, stopped},
		{"an engine that does not start", "restart", 1, 1, stopped},
		{"an engine that does not answer", version, 1, 1, stopped},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m, failed := githubs(t, noble, onOverlay), 0
				well := m.answers[test.call]
				m.answers[test.call] = func(ctx context.Context, out io.Writer) error {
					if failed++; failed <= test.fails {
						return errors.New("it broke")
					}
					if well == nil {
						return nil
					}
					return well(ctx, out)
				}
				code := m.run(t.Context(), []string{onOverlay}, io.Discard)
				if times := m.times(test.call); code != test.code || times != test.called || m.times("update") != max(1, m.times("--download-only")) {
					t.Errorf("it ended with %d after %d calls: %q", code, times, m.calls)
				}
				if code == stopped && !strings.Contains(m.log.String(), "it broke") {
					t.Errorf("it does not say why it ended: %s", m.log.String())
				}
			})
		})
	}
}

// TestAnUpdateThatFailedIsToldWithItsDownload: the download then says only that
// there is no such version.
func TestAnUpdateThatFailedIsToldWithItsDownload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := githubs(t, noble, onOverlay)
		m.answers["update"] = func(context.Context, io.Writer) error { return errors.New("the mirror is away") }
		m.answers["--download-only"] = func(context.Context, io.Writer) error { return errors.New("no such version") }
		code := m.run(t.Context(), []string{onOverlay}, io.Discard)
		if said := m.log.String(); code != stopped || strings.Count(said, "the mirror is away") != 3 || strings.Count(said, "no such version") != 3 {
			t.Errorf("it ended with %d and said %s", code, said)
		}
	})
}

// hangs is a program that does not end by itself.
func hangs(ctx context.Context, _ io.Writer) error {
	<-ctx.Done()
	return context.Cause(ctx)
}

func TestADownloadThatHangsIsTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, began := githubs(t, noble, onOverlay), time.Now()
		m.answers["--download-only"] = func(ctx context.Context, out io.Writer) error {
			if m.times("--download-only") > 1 {
				return nil
			}
			return hangs(ctx, out)
		}
		code := m.run(t.Context(), []string{onOverlay}, io.Discard)
		if took := time.Since(began); code != agrees || took != 100*time.Second || !strings.Contains(m.log.String(), "the limit of 1m30s ended") {
			t.Errorf("it ended with %d after %s and said %s", code, took, m.log.String())
		}
	})
}

// TestAnEngineThatDoesNotStartSaysWhy: only its journal has the reason, and
// nobody can read it once the machine is gone.
func TestAnEngineThatDoesNotStartSaysWhy(t *testing.T) {
	for _, test := range []struct {
		name string
		does func(context.Context, io.Writer) error
		says string
	}{
		{"it ends", func(context.Context, io.Writer) error { return errors.New("exit status 1") }, "exit status 1"},
		{"it hangs", hangs, "it is not ready after 1m0s"},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := githubs(t, noble, onOverlay)
				m.answers["restart"] = test.does
				m.answers["journalctl --unit=docker.service"] = func(ctx context.Context, out io.Writer) error {
					if ctx.Err() != nil {
						return context.Cause(ctx)
					}
					_, err := io.WriteString(out, "no such storage driver\n")
					return err
				}
				code := m.run(t.Context(), []string{onOverlay}, io.Discard)
				said := m.log.String()
				if code != stopped || !strings.Contains(said, "no such storage driver") || !strings.Contains(said, test.says) {
					t.Errorf("it ended with %d and said %s", code, said)
				}
			})
		})
	}
}

func TestACallThatHangsEndsByItsLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, began := githubs(t, noble, onOverlay), time.Now()
		m.answers["--no-download"] = hangs
		code := m.run(t.Context(), []string{onOverlay}, io.Discard)
		if took := time.Since(began); code != stopped || took != callLimit || !strings.Contains(m.log.String(), "the limit of 7m0s ended") {
			t.Errorf("it ended with %d after %s and said %s", code, took, m.log.String())
		}
	})
}

// TestTheCallEndsBeforeItsJob: GitHub takes the machine of a job that has no time
// left, and nothing then says what hung.
func TestTheCallEndsBeforeItsJob(t *testing.T) {
	read, err := workflow.Read("../../..")
	if err != nil {
		t.Fatal(err)
	}
	if of := time.Duration(read["ci.yml"].Jobs["docker"].Minutes) * time.Minute; callLimit >= of {
		t.Errorf("the call has %s and its job %s", callLimit, of)
	}
}

func TestAProgramThatFailsIsNamed(t *testing.T) {
	var out, log strings.Builder
	if err := start(t.Context(), &out, &log, "go", "env", "GOOS"); err != nil || strings.TrimSpace(out.String()) != runtime.GOOS || log.String() != "$ go env GOOS\n" {
		t.Errorf("it wrote %q, and %q in the log: %v", out.String(), log.String(), err)
	}
	if err := start(t.Context(), io.Discard, &log, "go", "nothing"); err == nil || !strings.HasPrefix(err.Error(), "go nothing: exit status") {
		t.Errorf("a program that fails gives %v", err)
	}
	if !strings.Contains(log.String(), "unknown command") {
		t.Errorf("why it failed is not in the log: %q", log.String())
	}
	ended, end := context.WithCancelCause(t.Context())
	end(errors.New("the limit ended"))
	if err := start(ended, io.Discard, &log, "go", "version"); err == nil || err.Error() != "go version: the limit ended" {
		t.Errorf("a call that ended gives %v", err)
	}
}

func TestAnotherKeyIsRefused(t *testing.T) {
	long := strings.Repeat("a", maxKey+1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text := "a key"
		if r.URL.Path == "/long" {
			text = long
		}
		if _, err := io.WriteString(w, text); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	sum, sumOfLong := sha256.Sum256([]byte("a key")), sha256.Sum256([]byte(long))
	if key, err := fetch(t.Context(), server.URL, hex.EncodeToString(sum[:])); err != nil || string(key) != "a key" {
		t.Errorf("the known one gives %q, %v", key, err)
	}
	if key, err := fetch(t.Context(), server.URL, keySum); err == nil || key != nil {
		t.Errorf("%q is trusted", key)
	}
	if key, err := fetch(t.Context(), server.URL+"/long", hex.EncodeToString(sumOfLong[:])); err == nil {
		t.Errorf("a file of %d bytes is read whole", len(key))
	}
}
