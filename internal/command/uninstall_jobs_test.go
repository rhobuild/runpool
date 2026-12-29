// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// waits has a runner wait for a job in its capsule, which may begin one after a while and ends by itself later.
// It fails the test when somebody ends it with its job.
func (m *machine) waits(runner string, begins, lasts time.Duration) (over <-chan struct{}) {
	m.Helper()
	ended := make(chan struct{})
	m.runs(runner, func(ctx context.Context, p enginetest.Process) int {
		defer close(ended)
		protocol.Say(p.Out, protocol.Word{Word: protocol.Ready}) //nolint:errcheck // the test fails when nobody hears it
		select {
		case <-ctx.Done():
			return 0
		case <-time.After(begins):
		}
		protocol.Say(p.Out, protocol.Word{Word: protocol.Busy}) //nolint:errcheck // the same
		select {
		case <-ctx.Done():
			m.Errorf("the job of %s was ended", runner)
		case <-time.After(lasts):
		}
		return 0
	})
	return ended
}

// TestAJobThatBeganSinceTheCheckGoesOn: an instance is checked for longer than it takes to begin one. Whoever
// says that there is one is believed, and a GitHub that does not let the runner go says that there may be.
func TestAJobThatBeganSinceTheCheckGoesOn(t *testing.T) {
	const never = 24 * time.Hour
	for name, tc := range map[string]struct {
		sets   string
		begins time.Duration // as the capsule says
		breaks func(m *machine) (mend func())
	}{
		"its capsule says so":                     {"delete", 72 * time.Second, nil},
		"its capsule says so and nobody asks":     {"keep", 72 * time.Second, nil},
		"GitHub says so and its capsule does not": {"delete", never, func(m *machine) func() { run := m.takes(); return func() { m.github.Cancel(run) } }},
		"GitHub does not say":                     {"delete", never, func(m *machine) func() { return m.github.Break(simulator.RemoveRunner, simulator.Always(501)) }},
	} {
		t.Run(name, func(t *testing.T) {
			onMachine(t, func(m *machine) {
				over, mend := m.waits("linux-1", tc.begins, 10*time.Minute), func() {}
				if tc.breaks != nil {
					mend = tc.breaks(m)
				}
				began := time.Now()
				code, _, errs := m.confirms("--scale-sets", tc.sets)
				if long := time.Since(began); code != 1 || !shows(errs, []string{"linux-1", "a job"}) || !strings.Contains(errs, "Use the same command again") || !m.hasSet() || long > 3*time.Minute {
					m.Errorf("after %s it ends with %d, and says %q", long, code, errs)
				}
				select {
				case <-over:
					m.Error("its capsule was removed")
				default:
				}
				mend()
				if tc.begins != never {
					<-over
					synctest.Wait()
				}
				if code, _, errs := m.confirms("--scale-sets", tc.sets); code != 0 || m.hasSet() != (tc.sets == "keep") {
					m.Errorf("the next one ends with %d, GitHub has the set: %t, and it says %q", code, m.hasSet(), errs)
				}
				m.removed(nil)
			})
		})
	}
}

// TestARunnerThatDidNotGoIsHeardAgain before anybody removes it once more: it may have begun a job by then.
func TestARunnerThatDidNotGoIsHeardAgain(t *testing.T) {
	onMachine(t, func(m *machine) {
		m.waits("linux-1", 24*time.Hour, time.Hour)
		m.Break(enginetest.Remove, enginetest.Times(1, errors.New("it does not go")))
		if code, _, errs := m.confirms("--scale-sets", "keep"); code != 1 || !shows(errs, []string{"linux-1", "it does not go"}) {
			m.Errorf("it ends with %d, and says %q", code, errs)
		}
		m.has([]string{"linux-1", "linux-1"}) // its container, and the network that it is in
		if code, _, errs := m.confirms("--scale-sets", "keep"); code != 0 {
			m.Errorf("the next one ends with %d, and says %q", code, errs)
		}
		m.removed(nil)
	})
}

// slow is an engine that takes a while to remove each thing.
type slow struct{ *enginetest.Engine }

func (e slow) Remove(ctx context.Context, o engine.Object) error {
	<-time.After(10 * time.Second)
	return e.Engine.Remove(ctx, o)
}

// TestEachRunnerGoesOnceItWasHeard, however many there are: with the sets that stay GitHub gives them jobs until
// then, and the command says what becomes of one that begins at that moment.
func TestEachRunnerGoesOnceItWasHeard(t *testing.T) {
	onMachine(t, func(m *machine) {
		for _, runner := range []string{"linux-1", "linux-2", "linux-3"} {
			m.waits(runner, 90*time.Second, time.Hour)
		}
		m.engine = func(context.Context) (engine.Engine, error) { return slow{m.Engine}, nil }
		if code, out, errs := m.confirms("--scale-sets", "keep"); code != 0 || !strings.Contains(out, "ends with it") {
			m.Errorf("it ends with %d, and says %q and\n%s", code, errs, out)
		}
		m.removed(nil)
	})
}

// TestGitHubIsLeftAloneWhenItAsks, by whatever has to be asked next, for a while that is not longer than the one
// for which a job is waited for.
func TestGitHubIsLeftAloneWhenItAsks(t *testing.T) {
	for name, tc := range map[string]struct {
		at   simulator.Route
		wait time.Duration
		code int
	}{
		"for a runner":     {simulator.RemoveRunner, 3 * time.Minute, 0},
		"for a set":        {simulator.Delete, 3 * time.Minute, 0},
		"for a whole hour": {simulator.RemoveRunner, time.Hour, 1},
	} {
		t.Run(name, func(t *testing.T) {
			onMachine(t, func(m *machine) {
				m.github.Break(tc.at, simulator.Limited(1, tc.wait))
				began := time.Now()
				code, _, errs := m.confirms("--scale-sets", "delete")
				if long := time.Since(began); code != tc.code || long > 5*time.Minute || shows(errs, []string{"linux-1", "wait until"}) != (code == 1) {
					m.Errorf("after %s it ends with %d, and says %q", long, code, errs)
				}
				calls := m.github.Calls()
				first := slices.IndexFunc(calls, func(c simulator.Call) bool { return c.Route == tc.at })
				if next := calls[first+1:]; len(next) > 0 && next[0].At.Sub(calls[first].At) < tc.wait {
					m.Errorf("it was asked for %s %s later", next[0].Route, next[0].At.Sub(calls[first].At))
				}
			})
		})
	}
}

// TestAStoppedJobThatGitHubStillCounts is waited for, though not for ever, and the machine is cleaned all the same.
func TestAStoppedJobThatGitHubStillCounts(t *testing.T) {
	for counts, code := range map[time.Duration]int{2 * time.Minute: 0, time.Hour: 1} {
		onMachine(t, func(m *machine) {
			stays := m.whole()
			run := m.takes()
			ended := time.AfterFunc(counts, func() { m.github.Cancel(run) })
			defer ended.Stop()
			began, words := time.Now(), []string{"--scale-sets", "delete", "--stop-jobs"}
			got, _, errs := m.confirms(words...)
			if long := time.Since(began); got != code || long > 6*time.Minute || m.hasSet() != (code == 1) || (errs != "") != (code == 1) {
				m.Errorf("after %s it ends with %d, GitHub has the set: %t, and it says %q", long, got, m.hasSet(), errs)
			}
			m.has(stays)
			if code == 0 {
				return
			}
			if !shows(errs, []string{"linux-1", "GitHub says that it has a job"}) {
				m.Errorf("it says %q", errs)
			}
			<-time.After(counts)
			m.goesOn(stays, words...)
		})
	}
}

// takes has GitHub give a job to the runner of the instance.
func (m *machine) takes() simulator.Run {
	m.Helper()
	session, err := m.client.OpenSession(m.Context(), m.set.ID, "the controller")
	m.must(err)
	run := m.github.Queue(simulator.Job{Repository: "acme/app", Labels: []string{"linux"}})
	_, err = session.Poll(m.Context(), 1)
	m.must(errors.Join(err, session.Close(m.Context())))
	runner, err := m.github.StartRunner(m.runner.Encoded.Reveal())
	m.must(err)
	<-runner.Busy()
	return run
}
