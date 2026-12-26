// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
)

// The clock of a bubble begins with the year 2000, and Docker goes away then. The
// number of the first process is over what Linux gives, so nobody has it.
const (
	before = " 1999-12-31T23:59:00.5Z 4194305"
	after  = " 2000-01-01T00:00:01.5Z 4712"
)

// shortTime is what a test waits in the place of returnTime. Each second of it
// starts a process, which takes a time of its own.
const shortTime = 8 * time.Second

func TestTheReturnOfTheControllerIsTold(t *testing.T) {
	name := controller.Name("job", "controller")
	for _, test := range []struct {
		name string
		live bool
		// at first, and five seconds later.
		first, then string
		same        bool
		says        string
		asks        string
		takes       time.Duration
	}{
		{"it is started late", false, "exited" + before, "running" + after, true, "Docker started the controller again", "", 5 * time.Second},
		{"an old start is no return", false, "running" + before, "running" + after, true, "Docker started the controller again", "", 5 * time.Second},
		{"it stays down", false, "exited" + before, "exited" + before, true, "did not start the controller again in 8s, and the trial did", "start " + name, shortTime},
		{"it falls again and again", false, "restarting" + before, "restarting" + after, true, "did not start the controller again in 8s, and it is restarting", "", shortTime},
		{"it lives through", true, "running" + before, "running" + before, true, "ran on, and its docker.sock is still the machine's", "", 0},
		{"its socket is another one", true, "running" + before, "running" + before, false, "its docker.sock is no longer the machine's, so the trial started it again", "restart " + name, 0},
		{"it is started all the same", true, "exited" + before, "running" + after, true, "Docker started the controller again", "", 5 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			one, asked := stage(t, map[string]string{name: test.first})
			folder := os.Getenv("TRIAL_TEST_DOCKER")
			synctest.Test(t, func(t *testing.T) {
				r, gone := begun(t, one), time.Now()
				r.sees = func(pid string) (bool, error) {
					if pid != "4194305" {
						t.Errorf("the socket of the process %s was looked at", pid)
					}
					return test.same, nil
				}
				time.AfterFunc(5*time.Second-time.Millisecond, func() { answer(t, folder, map[string]string{name: test.then}) })
				seen, err := r.again(t.Context(), test.live, gone, shortTime)
				if took := time.Since(gone); err != nil || !strings.Contains(seen, test.says) || took != test.takes {
					t.Errorf("after %s: %q, %v", took, seen, err)
				}
			})
			did := slices.DeleteFunc(asked(), func(one string) bool { return strings.HasPrefix(one, "inspect ") })
			if strings.Join(did, "; ") != test.asks {
				t.Errorf("Docker was asked for %q", did)
			}
		})
	}
}

func TestASocketThatCannotBeSeenIsNoAnswer(t *testing.T) {
	one, _ := stage(t, map[string]string{"inspect": "running" + before})
	r := begun(t, one)
	r.sees = func(string) (bool, error) { return false, os.ErrPermission }
	if seen, err := r.again(t.Context(), true, time.Now(), shortTime); !errors.Is(err, os.ErrPermission) || seen != "the controller ran on" {
		t.Errorf("%q, %v", seen, err)
	}
}

func TestAControllerThatCannotBeStartedIsNotWaitedFor(t *testing.T) {
	for _, test := range []struct{ state, says string }{
		{"exited" + before, "Docker did not start the controller again in 8s"},
		{"running" + before, "the controller ran on, and its docker.sock is no longer the machine's"},
	} {
		one, _ := stage(t, map[string]string{"inspect": test.state, "start": refused, "restart": refused})
		synctest.Test(t, func(t *testing.T) {
			r := begun(t, one)
			r.deadline = time.Now().Add(shortTime + 2*time.Second)
			r.sees = func(string) (bool, error) { return false, nil }
			if seen, err := r.again(t.Context(), true, time.Now(), shortTime); err == nil || seen != test.says {
				t.Errorf("%q, %v", seen, err)
			}
			began := time.Now()
			if _, err := r.finish(t.Context()); err == nil || time.Since(began) > time.Second {
				t.Errorf("after %s: %v", time.Since(began), err)
			}
		})
	}
}

func TestAStateIsReadWholeOrNotAtAll(t *testing.T) {
	one, asked := stage(t, map[string]string{"inspect": "running 2000-01-01T00:00:03.5Z 4712"})
	seen, err := one.stateOf(t.Context(), "a-container")
	if want := (state{"running", time.Date(2000, 1, 1, 0, 0, 3, 5e8, time.UTC), "4712"}); err != nil || seen != want {
		t.Errorf("%v, %v", seen, err)
	}
	if first := asked()[0]; first != "inspect --format {{.State.Status}} {{.State.StartedAt}} {{.State.Pid}} a-container" {
		t.Errorf("Docker was asked for %q", first)
	}
	for _, text := range []string{"", "running", "running today 4711", "running 2000-01-01T00:00:00Z"} {
		one, _ := stage(t, map[string]string{"inspect": text})
		if seen, err := one.stateOf(t.Context(), "a-container"); err == nil {
			t.Errorf("%q is read as %v", text, seen)
		}
	}
}

func TestTheSocketOfAContainerIsComparedWithTheMachines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docker.sock")
	put(t, filepath.Dir(path), "docker.sock", "")
	for _, test := range []struct {
		name string
		// make puts what the container has at the path.
		make func(t *testing.T, inside string) error
		same bool
		fine bool
	}{
		{"the same file", func(_ *testing.T, inside string) error { return os.Link(path, inside) }, true, true},
		{"another file", func(t *testing.T, inside string) error {
			put(t, filepath.Dir(inside), "docker.sock", "")
			return nil
		}, false, true},
		{"no file", func(*testing.T, string) error { return nil }, false, false},
		{"a link out of the container", func(_ *testing.T, inside string) error { return os.Symlink(path, inside) }, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			inside := filepath.Join(root, path)
			if err := os.MkdirAll(filepath.Dir(inside), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := test.make(t, inside); err != nil {
				t.Fatal(err)
			}
			if same, err := sameFile(root, path); same != test.same || (err == nil) != test.fine {
				t.Errorf("%v, %v", same, err)
			}
		})
	}
}
