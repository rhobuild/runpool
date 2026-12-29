// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// whole has the engine keep one of each thing of the instance: the capsule of the runner with a job, its cache
// volume, the uplink and an image. A doctor that was killed left something too. It gives what has to stay beside
// all that: an image that the machine had before, what is of another instance, and what has no more than the
// label of this one or of a doctor.
func (m *machine) whole() (stays []string) {
	m.Helper()
	m.works("linux-1")
	m.must(m.MakeVolume(m.Context(), m.cache, engine.Owner{Instance: m.instance, Part: engine.PartCache}))
	for _, instance := range []string{m.instance, "doctor", m.instance + "0"} {
		_, err := m.Uplink(m.Context(), instance)
		m.must(err)
	}
	m.Place(engine.KindVolume, "by-hand", engine.Owner{Instance: m.instance}.Labels())
	m.Place(engine.KindVolume, "by-hand-too", engine.Owner{Instance: "doctor"}.Labels())
	m.image("tools:1", false)
	return []string{"runpool-" + m.instance + "0-uplink", "by-hand", "by-hand-too", m.image("base:1", true)}
}

// image has the machine pull an image, which it may have had before Runpool, and gives its digest.
func (m *machine) image(reference string, before bool) (digest string) {
	m.Helper()
	arch := enginetest.Machine().Architecture
	name := m.Publish(reference, engine.Image{Architecture: arch}, nil, nil)
	_, err := m.Pull(m.Context(), name, arch, nil)
	m.must(err)
	_, digest, _ = strings.Cut(name, "@")
	m.changes(func(tx *state.Tx) error {
		return tx.ProposeImage(state.NewImage{Reference: reference, Digest: digest, Preexisting: before})
	})
	return digest
}

// changes writes in the state, as a controller did before it stopped.
func (m *machine) changes(change func(tx *state.Tx) error) {
	m.Helper()
	store, err := state.Open(m.Context(), m.folder)
	m.must(err)
	m.must(errors.Join(store.Update(m.Context(), change), store.Close()))
}

// has fails the test unless the machine has some things and no other, and no image but some, by their digests.
func (m *machine) has(those []string) {
	m.Helper()
	images, err := m.Images(m.Context())
	m.must(err)
	var left []string
	for _, one := range images {
		if one.Digest != "" { // Any other is that of a capsule of the test.
			left = append(left, one.Digest)
		}
	}
	for _, one := range m.Left() {
		left = append(left, one.Name)
	}
	if slices.Sort(left); !slices.Equal(left, slices.Sorted(slices.Values(those))) {
		m.Errorf("the machine has %q, and not %q", left, those)
	}
}

func (m *machine) hasSet() bool {
	m.Helper()
	_, there, err := m.client.SetByID(m.Context(), m.set.ID)
	m.must(err)
	return there
}

// removed fails the test when something of the instance is left on the machine but the file of the lock, or
// when something that has to stay is not.
func (m *machine) removed(stays []string) {
	m.Helper()
	m.has(stays)
	if files := slices.Collect(maps.Keys(m.files())); !slices.Equal(files, []string{state.LockFile}) {
		m.Errorf("its folder has %q", files)
	}
}

// goesOn uses the same command again, which has to end what an earlier one began.
func (m *machine) goesOn(stays []string, words ...string) {
	m.Helper()
	if code, out, errs := m.confirms(words...); code != 0 || errs != "" || m.hasSet() {
		m.Errorf("the next one ends with %d, GitHub has the set: %t, and it says %q and\n%s", code, m.hasSet(), errs, out)
	}
	m.removed(stays)
}

// step is a question of the command to the engine or to GitHub, and which one of its kind it is. Done says that
// the answer is what gets lost, and not the question.
type step struct {
	kind   string
	number int
	done   bool
}

// killed has the command that removes all die at a step, or at none, and the same one go on after it. It gives
// how many steps of each kind the first one came to.
func killed(t *testing.T, at step) (came map[string]int) {
	came = map[string]int{}
	onMachine(t, func(m *machine) {
		stays := m.whole()
		ctx, kill := context.WithCancel(m.Context())
		defer kill()
		var mu sync.Mutex
		dead := false
		dies := func(when bool) bool {
			if when {
				dead = true
				kill()
			}
			return dead
		}
		asks := func(kind string) bool { // Whoever is dead asks nothing.
			mu.Lock()
			defer mu.Unlock()
			if dead {
				return true
			}
			came[kind]++
			return dies(at == step{kind, came[kind], false})
		}
		answered := func(kind string) bool {
			mu.Lock()
			defer mu.Unlock()
			return !dead && at == step{kind, came[kind] + 1, true} && dies(true)
		}
		gone := errors.New("whoever asks is dead")
		mends := []func(){
			m.Break(enginetest.Everything, enginetest.Always(gone).Of(func(c enginetest.Call) bool { return asks("engine " + string(c)) })),
			m.github.Break(simulator.Everything, simulator.Never().Of(func(r simulator.Route) bool { return asks("GitHub " + string(r)) })),
		}
		if of, call, _ := strings.Cut(at.kind, " "); of == "engine" {
			mends = append(mends, m.Break(enginetest.Call(call), enginetest.Done(1, gone).Of(func(enginetest.Call) bool { return answered(at.kind) })))
		} else if of == "GitHub" {
			mends = append(mends, m.github.Break(simulator.Route(call), simulator.Done(1, 501).Of(func(simulator.Route) bool { return answered(at.kind) })))
		}
		words := []string{"--scale-sets", "delete", "--stop-jobs"}
		code, out, errs := m.typesFor(ctx, append([]string{"--confirm", m.instance, "--config", m.config}, words...)...)
		synctest.Wait()
		for _, mend := range mends {
			mend()
		}
		if at.kind == "" {
			if code != 0 || errs != "" || m.hasSet() {
				m.Errorf("it ends with %d, GitHub has the set: %t, and it says %q and\n%s", code, m.hasSet(), errs, out)
			}
			m.removed(stays)
			return
		}
		if !dead || code != 1 {
			m.Errorf("it never died, ends with %d and came to %v", code, came)
		}
		m.goesOn(stays, words...)
	})
	return came
}

// TestUninstallGoesOnFromEachStep: whenever it is killed, the same command leaves nothing of the instance, and
// takes nothing that is not its own. What hears a capsule is left out: it does so before anything goes, and
// may be done before it asked all of it.
func TestUninstallGoesOnFromEachStep(t *testing.T) {
	came := killed(t, step{})
	for _, kind := range slices.Sorted(maps.Keys(came)) {
		if slices.Contains([]string{"engine Output", "engine Wait", "engine State"}, kind) {
			continue
		}
		for n := range came[kind] {
			for _, done := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s %d answered %t", kind, n+1, done), func(t *testing.T) { killed(t, step{kind, n + 1, done}) })
			}
		}
	}
}

// TestWhatFailsKeepsNothingElse, and the state has it for the same command, which ends it later. A scale set
// waits for its runners: GitHub would forget them with it, and the jobs that they have.
func TestWhatFailsKeepsNothingElse(t *testing.T) {
	broken := errors.New("it does not work")
	for name, tc := range map[string]struct {
		breaks func(m *machine) (mend func())
		says   string
		left   func(m *machine) []string // on the machine
		set    bool                      // GitHub has the set
	}{
		"a container that does not go": {func(m *machine) func() { // of a runner that GitHub has let go of already
			m.changes(func(tx *state.Tx) error { return tx.RecordRunnerAbsent(3) })
			first := true
			return m.Break(enginetest.Remove, enginetest.Never().Of(func(enginetest.Call) bool { defer func() { first = false }(); return first }))
		}, "remove the container linux-1", func(*machine) []string { return []string{"linux-1"} }, true},
		"a cache volume": {func(m *machine) func() { // after a container and two networks
			return m.Break(enginetest.Remove, enginetest.Times(1, broken).After(3))
		}, "remove the volume runpool-cache-", func(m *machine) []string { return []string{m.cache} }, false},
		"a runner":    {func(m *machine) func() { return m.github.Break(simulator.RemoveRunner, simulator.Always(501)) }, "take the runner linux-1 out of GitHub", nil, true},
		"a scale set": {func(m *machine) func() { return m.github.Break(simulator.Delete, simulator.Always(501)) }, "delete the scale set linux.x64.", nil, true},
		"an image": {func(m *machine) func() {
			m.image("tools:2", false)
			return m.Break(enginetest.RemoveImage, enginetest.Times(1, broken))
		}, "tools:1", func(m *machine) []string {
			images, err := m.Images(m.Context())
			m.must(err)
			for _, one := range images {
				if one.Digest != "" {
					return []string{one.Digest} // The first that was pulled.
				}
			}
			return nil
		}, false},
		"what a doctor left": {func(m *machine) func() {
			before := m.sweep
			m.sweep = func(context.Context, engine.Engine) error { return controller.ErrChecked }
			return func() { m.sweep = before }
		}, controller.ErrChecked.Error(), func(*machine) []string { return []string{"runpool-doctor-uplink"} }, false},
	} {
		t.Run(name, func(t *testing.T) {
			onMachine(t, func(m *machine) {
				stays, left := m.whole(), []string(nil)
				if tc.left != nil {
					left = tc.left(m)
				}
				mend, words := tc.breaks(m), []string{"--scale-sets", "delete", "--stop-jobs"}
				code, _, errs := m.confirms(words...)
				mend()
				if code != 1 || !strings.Contains(errs, tc.says) || !strings.Contains(errs, "Use the same command again") || m.hasSet() != tc.set {
					m.Errorf("it ends with %d, GitHub has the set: %t, and it says %q", code, m.hasSet(), errs)
				}
				m.has(append(left, stays...))
				if _, out, _ := m.types(); slices.Contains(left, m.cache) && !shows(out, []string{m.cache, "3.0 GiB"}) {
					m.Errorf("the state says\n%s", out)
				}
				m.goesOn(stays, words...)
			})
		})
	}
}

// TestTheStateGoesLast, and only once the engine said that it has nothing more: a controller that was killed may
// have asked it for something that comes late. One that is lost or goes silent is not waited for again and again.
func TestTheStateGoesLast(t *testing.T) {
	type breaks func(m *machine) (mend func())
	away := engine.ErrUnavailable.Error()
	after := func(then func(m *machine)) breaks {
		return func(m *machine) func() {
			m.engine = func(context.Context) (engine.Engine, error) { return late{m.Engine, func() { then(m) }}, nil }
			return func() {}
		}
	}
	silent := func(from enginetest.Call) breaks {
		return func(m *machine) func() {
			m.image("tools:2", false)
			is := false
			return m.Break(enginetest.Everything, enginetest.Never().Of(func(c enginetest.Call) bool { is = is || c == from; return is }))
		}
	}
	for name, tc := range map[string]struct {
		breaks breaks
		within time.Duration
		says   string
	}{
		"more has come": {after(func(m *machine) {
			m.Place(engine.KindNetwork, "late", engine.Owner{Instance: m.instance, Part: engine.PartNetwork, Runner: "linux-9"}.Labels())
		}), 2 * time.Minute, "the network late"},
		"more of a runner has come and went": {func(m *machine) func() {
			answers := 0
			m.engine = func(context.Context) (engine.Engine, error) { return brief{m.Engine, m.instance, &answers}, nil }
			return func() {}
		}, 2 * time.Minute, "the network late"},
		"the engine is lost at the end": {after(func(m *machine) { m.Break(enginetest.Owned, enginetest.Times(1, engine.ErrUnavailable)) }), 2 * time.Minute, away},
		"the engine is lost at the start": {func(m *machine) func() {
			run, is := m.takes(), false
			mend := m.Break(enginetest.Everything, enginetest.Always(engine.ErrUnavailable).Of(func(c enginetest.Call) bool { is = is || c == enginetest.Stop; return is }))
			return func() { mend(); m.github.Cancel(run) }
		}, 2 * time.Minute, away},
		"the engine goes silent at a runner":    {silent(enginetest.Stop), 6 * time.Minute, away},
		"the engine goes silent at a container": {silent(enginetest.Remove), 12 * time.Minute, away},
		"the engine goes silent at a question":  {silent(enginetest.Image), time.Minute, away},
		"the engine goes silent at an image":    {silent(enginetest.RemoveImage), 12 * time.Minute, away},
	} {
		t.Run(name, func(t *testing.T) {
			onMachine(t, func(m *machine) {
				stays, all := m.whole(), m.engine
				mend, words, began := tc.breaks(m), []string{"--scale-sets", "delete", "--stop-jobs"}, time.Now()
				code, _, errs := m.confirms(words...)
				if long := time.Since(began); code != 1 || !strings.Contains(errs, tc.says) || !strings.Contains(errs, "Use the same command again") || long > tc.within {
					m.Errorf("after %s it ends with %d, and says %q", long, code, errs)
				}
				mend()
				m.engine = all
				if code, out, _ := m.types(); code != 0 {
					m.Errorf("the state says\n%s", out)
				}
				m.goesOn(stays, words...)
			})
		})
	}
}

// late is an engine in which something happens just after an image was removed, which comes last.
type late struct {
	*enginetest.Engine
	then func()
}

func (e late) RemoveImage(ctx context.Context, name string) error {
	defer e.then()
	return e.Engine.RemoveImage(ctx, name)
}

// brief is an engine that has something more of a runner in its second answer about an instance, and in no other.
type brief struct {
	*enginetest.Engine
	instance string
	answers  *int
}

func (e brief) Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error) {
	all, err := e.Engine.Owned(ctx, of)
	if of == (engine.Owner{Instance: e.instance}) {
		if *e.answers++; *e.answers == 2 {
			of.Part, of.Runner = engine.PartNetwork, "linux-1"
			all = append(all, engine.Object{Kind: engine.KindNetwork, ID: "late", Name: "late", Owner: of})
		}
	}
	return all, err
}

// TestAnImageThatIsStillPulledGoes: the engine may go on for a while with what a controller that was stopped had
// asked for, and no label says whose an image is.
func TestAnImageThatIsStillPulledGoes(t *testing.T) {
	onMachine(t, func(m *machine) {
		m.image("ant:1", false) // the first one that is asked for
		time.AfterFunc(30*time.Second, m.Break(enginetest.Image, enginetest.Always(engine.ErrNotFound)))
		m.goesOn(nil, "--scale-sets", "delete")
	})
}

// TestAnImageThatSomebodyNeedsStays, and is told: what he does with it keeps no instance.
func TestAnImageThatSomebodyNeedsStays(t *testing.T) {
	onMachine(t, func(m *machine) {
		m.image("tools:1", false)
		m.Break(enginetest.RemoveImage, enginetest.Always(engine.ErrInUse))
		if code, out, errs := m.confirms("--scale-sets", "delete"); code != 0 || !shows(out, []string{"tools:1", "stays"}) {
			m.Errorf("it ends with %d, and says %q and\n%s", code, errs, out)
		}
	})
}

// TestTheImagesOfAnotherEngineStay: a state that was restored on another machine knows nothing of what is there.
func TestTheImagesOfAnotherEngineStay(t *testing.T) {
	onMachine(t, func(m *machine) {
		of := enginetest.Machine()
		of.ID = "of-another-machine"
		m.changes(func(tx *state.Tx) error { return tx.RecordEngine(engineOf(of)) })
		stays := m.image("tools:1", false)
		if code, out, errs := m.confirms("--scale-sets", "delete"); code != 0 || !shows(out, []string{"Not removed", "images"}) {
			m.Errorf("it ends with %d, and says %q and\n%s", code, errs, out)
		}
		m.removed([]string{stays})
	})
}

// TestASetThatWasRetiringGoes: the controller had begun with it when it was stopped.
func TestASetThatWasRetiringGoes(t *testing.T) {
	onMachine(t, func(m *machine) {
		m.changes(func(tx *state.Tx) error { return tx.RetireScaleSet(1) })
		m.goesOn(nil, "--scale-sets", "delete")
	})
}
