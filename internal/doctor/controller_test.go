// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package doctor

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// lives has loops of a controller give a sign of life.
func lives(loops ...state.LoopName) func(tx *state.Tx) error {
	return func(tx *state.Tx) (all error) {
		for _, one := range loops {
			all = errors.Join(all, tx.RecordHeartbeat(one, ""))
		}
		return all
	}
}

// inForce has the state say that jobs begin in an image.
func inForce(reference, digest string) func(tx *state.Tx) error {
	return func(tx *state.Tx) error {
		return errors.Join(tx.ProposeImage(state.NewImage{Reference: reference, Digest: digest}),
			tx.RecordImageCheckPassed(reference, digest, "2.339.1"), tx.MakeImageCurrent(reference, digest))
	}
}

// TestAControllerThatRuns is told as the state shows it. The last check there is a yes or a no of this one
// only when it surely made that: the controller before it may have had another machine.
func TestAControllerThatRuns(t *testing.T) {
	type steps = []func(tx *state.Tx) error
	const theirs = "not looked at the check of this machine: the controller that runs makes it before its first job, and the state does not say that it has"
	all := lives(state.LoopSessions, state.LoopCount, state.LoopDisk, state.LoopNetwork, state.LoopRunner)
	some := lives(state.LoopCount, state.LoopDisk, state.LoopNetwork, state.LoopRunner)
	began := (*state.Tx).RecordControllerStarted
	passes := func(tx *state.Tx) error { return tx.RecordIsolationCheck("none", []string{"udp over IPv6"}, nil) }
	fails := func(tx *state.Tx) error { return tx.RecordIsolationCheck("none", nil, []string{"host_hears_no_job"}) }
	serves := func(tx *state.Tx) error { return errors.Join(all(tx), tx.RecordStarted(), tx.OpenAdmission()) }
	closes := func(code, why string) func(tx *state.Tx) error {
		return func(tx *state.Tx) error {
			return errors.Join(all(tx), tx.RecordStarted(), tx.CloseAdmission(code, why))
		}
	}
	for name, tc := range map[string]struct {
		did  steps    // a minute each
		says []string // beside what is good of the machine
	}{
		"it takes jobs": {steps{began, passes, serves}, []string{
			"good the check of this machine: the controller that runs made it. The last one passed, at 2000-01-01 00:01 UTC. It rests on the form of the networks alone for udp over IPv6"}},
		"its check failed": {steps{began, fails, closes("isolation_failed", "host_hears_no_job: a job reached 192.168.1.7:22")}, []string{
			"bad the controller that runs: no job begins on this machine, since it does not keep one in: host_hears_no_job: a job reached 192.168.1.7:22",
			"bad the check of this machine: the controller that runs made it. The last one failed, at 2000-01-01 00:01 UTC: host_hears_no_job"}},
		"it keeps jobs away after its check": {steps{began, passes, closes("disk_low", "the disk has 1GiB free")}, []string{
			"bad the controller that runs: the disk has 1GiB free", "good the check of this machine: the controller that runs made it"}},
		"it keeps jobs away before its check": {steps{passes, began, closes("disk_low", "the disk has 1GiB free")}, []string{
			"bad the controller that runs: the disk has 1GiB free", theirs + ". The last one passed, at 2000-01-01 00:00 UTC"}},
		"it has only begun": {steps{began}, []string{theirs + ". None has ended yet"}},
		"the one before it was stopped": {steps{began, passes, closes("stopping", "the controller stops"), began}, []string{
			theirs + ". The last one passed, at 2000-01-01 00:01 UTC"}},
		"the one before it failed": {steps{began, fails, closes("isolation_failed", "found"), began}, []string{theirs + ". The last one failed, at 2000-01-01 00:01 UTC: host_hears_no_job"}},
		"it cannot check": {steps{began, func(tx *state.Tx) error {
			return errors.Join(all(tx), tx.CloseAdmission("isolation_unchecked", "no job reaches its server"))
		}}, []string{theirs + " (no job reaches its server). None has ended yet"}},
		"one of its loops stands": {steps{began, passes, serves, some, some, some, some}, []string{
			"bad the loop sessions of the controller that runs: this loop of the controller has given no sign of life", "good the check of this machine: the controller that runs made it"}},
		"the state takes no word of it": {steps{began, passes, serves, nil, nil, nil, nil}, []string{
			"bad the controller that runs: a program has the name of this instance, and the state has no new sign of life of any loop", theirs + ". The last one passed"}},
	} {
		t.Run(name, func(t *testing.T) {
			facts := enginetest.Machine()
			facts.Outlives = true
			on(t, facts, func(w *world) {
				w.wrote(true, inForce("registry.example/runner:1", "sha256:"+strings.Repeat("a", 64)))
				for _, did := range tc.did {
					w.wrote(true, did)
					<-time.After(time.Minute)
				}
				w.tells(tc.says)
			})
		})
	}
}

// tells looks, and has all that is wrong and what is said of the check be these.
func (w *world) tells(says []string) {
	w.Helper()
	lines, _ := w.looks(w.Context())
	var found []string
	for line := range strings.Lines(lines) {
		if !strings.HasPrefix(line, "good") || strings.HasPrefix(line, "good "+theMachine) {
			found = append(found, line)
		}
	}
	same := len(found) == len(says)
	for i := range min(len(found), len(says)) {
		same = same && strings.HasPrefix(found[i], says[i])
	}
	if !same {
		w.Errorf("it says\n%s\ninstead of\n%s", strings.Join(found, ""), strings.Join(says, "\n"))
	}
}

// TestADamagedStateIsTold, also one that can be read: no controller would have it.
func TestADamagedStateIsTold(t *testing.T) {
	for name, damages := range map[string]func(path string) error{
		"its last page": func(path string) error { // which holds nothing of its first ones
			text, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			copy(text[len(text)-4096:], strings.Repeat("\xff", 4096))
			return os.WriteFile(path, text, 0o600)
		},
		"the name of its instance": func(path string) error {
			db, err := sql.Open("sqlite", path)
			if err != nil {
				return err
			}
			_, err = db.Exec("UPDATE host SET instance = ?", engine.AnyInstance)
			return errors.Join(err, db.Close())
		},
	} {
		t.Run(name, func(t *testing.T) {
			on(t, enginetest.Machine(), func(w *world) {
				w.wrote(false, nil)
				if err := damages(filepath.Join(w.dir, state.File)); err != nil {
					w.Fatal(err)
				}
				lines, _ := w.looks(w.Context())
				for line := range strings.Lines(lines) {
					if strings.HasPrefix(line, "bad the state: ") && strings.Contains(line, state.ErrDamaged.Error()) {
						return
					}
				}
				w.Errorf("it says\n%s", lines)
			})
		})
	}
}

// TestTheCheckStandsForTheJobOfTheNextController, by the images that the state has in force. In the place of
// another job it would try a way that none goes, and say yes of a machine that then stays closed.
func TestTheCheckStandsForTheJobOfTheNextController(t *testing.T) {
	const (
		small, large = "registry.example/small", "registry.example/large"
		mine, other  = "9.9.9.9:3128", "9.9.9.10:3128" // the proxies that images name
	)
	digest := func(of string) string { return "sha256:" + strings.Repeat(of, 64) }
	has := func(w *world, name, proxy string) {
		w.engine.Add(engine.Image{Architecture: "amd64", Names: []string{name}, Variables: []string{"https_proxy=http://" + proxy}}, nil)
	}
	for name, tc := range map[string]struct {
		change func(w *world)
		says   string
	}{
		"only one has an image in force": {func(w *world) {
			has(w, small+":1", other) // of a tag that has moved since
			has(w, small+"@"+digest("a"), mine)
			w.wrote(false, inForce(small+":1", digest("a")))
		}, "good the check of this machine: in the place of a job of the profile small, which has to reach " + mine + ","},
		"none has one yet": {func(w *world) { has(w, small+":1", mine); has(w, large+":1", other) },
			"good the check of this machine: in the place of a job of the profile small, which has to reach " + mine + ","},
		"the files of one are wrong": {func(w *world) {
			w.files[0].Err = errors.New("no such file")
			has(w, small+"@"+digest("a"), mine)
			has(w, large+"@"+digest("b"), other)
			w.wrote(false, inForce(small+":1", digest("a")))
			w.wrote(false, inForce(large+":1", digest("b")))
		}, "good the check of this machine: in the place of a job of the profile large, which has to reach " + other + ","},
		"one is too large": {func(w *world) { w.file.Profiles[0].CPU = 64e9 },
			"good the check of this machine: in the place of a job of the profile large, which has to reach github.com:443"},
		"no job could begin": {func(w *world) {
			w.files[0].Err, w.files[1].Err = errors.New("no such file"), errors.New("no such file")
		},
			"not looked at the check of this machine: no job of any profile could begin on this machine"},
		"none has one yet, and the engine does not say its images": {func(w *world) { w.engine.Break(enginetest.Image, enginetest.Always(engine.ErrUnavailable)) },
			"not looked at the check of this machine: the profile small: "},
		"the engine does not say its images": {func(w *world) {
			w.wrote(false, inForce(small+":1", digest("a")))
			w.engine.Break(enginetest.Image, enginetest.Always(engine.ErrUnavailable))
		}, "not looked at the check of this machine: the images of the jobs are not known: "},
	} {
		t.Run(name, func(t *testing.T) {
			on(t, enginetest.Machine(), func(w *world) {
				w.file.Profiles = []config.Profile{{Name: "small", CPU: 1e9, Memory: 1 * gib, Image: small + ":1"}, {Name: "large", CPU: 2e9, Memory: 4 * gib, Image: large + ":1"}}
				w.file.Targets[0].Profiles, w.files = []string{"small", "large"}, make([]config.Files, 2)
				tc.change(w)
				if lines, _ := w.looks(w.Context()); !strings.Contains(lines, "\n"+tc.says) {
					w.Errorf("it does not say %q but\n%s", tc.says, lines)
				}
			})
		})
	}
}
