// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// confirms removes the instance, with some more words.
func (m *machine) confirms(words ...string) (code int, out, errs string) {
	return m.types(append([]string{"--confirm", m.instance, "--config", m.config}, words...)...)
}

// TestTheWordsThatNobodyWroteAreNotSupplied: a scale set that is deleted has jobs that wait.
func TestTheWordsThatNobodyWroteAreNotSupplied(t *testing.T) {
	for _, words := range [][]string{{"--confirm=one"}, {"--confirm=one", "--scale-sets=remove"}, {"--confirm=", "--scale-sets=keep"}, {"--scale-sets="}} {
		onMachine(t, func(m *machine) {
			if code, out, errs := m.types(words...); code != 2 || out != "" {
				m.Errorf("%q ends with %d, and says %q and %q", words, code, out, errs)
			}
		})
	}
}

// TestTheShownCommandsRun as they are printed: the first one with the configuration, and the second one
// where that is lost and GitHub refuses whoever asks. That one leaves the scale set there, and says so.
func TestTheShownCommandsRun(t *testing.T) {
	for n, stays := range []bool{false, true} {
		onMachine(t, func(m *machine) {
			words, mend := append(m.shown(2)[n], "--config", m.config), func() {}
			if stays {
				words[len(words)-1] = filepath.Join(m.TempDir(), "lost")
				mend = m.github.Break(simulator.Everything, simulator.Always(401))
			}
			code, out, errs := m.types(words...)
			mend()
			if code != 0 || errs != "" || m.hasSet() != stays || strings.Contains(out, "still at GitHub") != stays {
				m.Errorf("%q ends with %d, GitHub has the set: %t, and it says %q and\n%s", words, code, m.hasSet(), errs, out)
			}
			if !strings.HasSuffix(out, "\n  docker compose down --volumes\n") {
				m.Errorf("a stopped controller may start again, and make a new instance:\n%s", out)
			}
			m.removed(nil)
		})
	}
}

// shown gives the words of each command that the look prints, as many as it should. What comes before them
// starts the program from the machine.
func (m *machine) shown(many int) (all [][]string) {
	m.Helper()
	_, out, _ := m.types()
	for line := range strings.Lines(out) {
		if words, is := strings.CutPrefix(line, "  docker compose run --rm runpool uninstall "); is {
			all = append(all, strings.Fields(words))
		}
	}
	if len(all) != many || strings.Contains(out, "--volumes") { // which takes the state before what it knows of
		m.Fatalf("it prints\n%s", out)
	}
	return all
}

// TestNothingIsTouchedBeforeAllIsKnown: what goes first cannot be brought back once something else fails.
func TestNothingIsTouchedBeforeAllIsKnown(t *testing.T) {
	for name, tc := range map[string]struct {
		breaks func(m *machine)
		says   string
	}{
		"an engine that gives a part": {func(m *machine) {
			m.engine = func(context.Context) (engine.Engine, error) { return partly{m.Engine}, nil }
		}, errPart.Error()},
		"an engine that is silent": {func(m *machine) { m.Break(enginetest.Owned, enginetest.Never()) }, "it did not answer in 30s"},
		"a disk that is full": {func(m *machine) {
			m.take = func(context.Context, string, string, controller.Engine) (*state.Store, error) {
				return nil, state.ErrDiskFull
			}
		}, "start it with `docker compose up -d`"},
		"another instance":                   {func(m *machine) { m.instance += "0" }, controller.ErrOtherInstance.Error()},
		"a state that is damaged":            {func(m *machine) { m.damage("runners") }, "--scale-sets keep"},
		"no configuration":                   {func(m *machine) { m.config += "0" }, "--scale-sets keep"},
		"a credential that is refused":       {func(m *machine) { m.github.Break(simulator.Address, simulator.Always(401)) }, "--scale-sets keep:\nlinux.x64."},
		"a job that the state does not know": {func(m *machine) { m.works("linux-2") }, "linux-2 has a job"},
		"a job that speaks for its capsule, and to the terminal": {func(m *machine) {
			m.works("linux-2", protocol.Word{Word: protocol.Failed, Why: "\x1b[2Jnothing"})
		}, "linux-2 may have a job"},
		"a runner that nobody hears": {func(m *machine) {
			m.works("linux-2")
			m.Break(enginetest.Output, enginetest.Never())
		}, "linux-2 may have a job"},
	} {
		t.Run(name, func(t *testing.T) {
			onMachine(t, func(m *machine) {
				tc.breaks(m)
				before := len(m.Left())
				code, _, errs := m.confirms("--scale-sets", "delete")
				_, there, err := m.client.SetByID(m.Context(), m.set.ID)
				if code != 1 || !strings.Contains(errs, tc.says) || !strings.Contains(errs, "Nothing was touched") || strings.Contains(errs, "\x1b") {
					m.Errorf("it ends with %d, and says %q", code, errs)
				}
				if len(m.Left()) != before || !there && err == nil {
					m.Errorf("the engine has %d things of %d, and that GitHub has the set is %t", len(m.Left()), before, there)
				}
			})
		})
	}
}

// works has a runner at a job in a capsule that goes on by itself, and says so. With other words it says those
// alone: a job is root there, and may push out of the log what its capsule said, and keep it from saying more.
func (m *machine) works(runner string, words ...protocol.Word) {
	m.Helper()
	if len(words) == 0 {
		words = []protocol.Word{{Word: protocol.Ready}, {Word: protocol.Busy}}
	}
	m.runs(runner, func(ctx context.Context, p enginetest.Process) int {
		for _, word := range words {
			if protocol.Say(p.Out, word) != nil {
				return 1
			}
		}
		<-ctx.Done()
		return 0
	})
}

// runs has a runner in a capsule with a program.
func (m *machine) runs(runner string, inside enginetest.Program) {
	m.Helper()
	const program = "/works"
	image := m.Add(engine.Image{Architecture: enginetest.Machine().Architecture}, map[string]enginetest.Program{program: inside})
	of := engine.Owner{Instance: m.instance, Part: engine.PartNetwork, Runner: runner}
	m.Place(engine.KindNetwork, runner, of.Labels())
	on := m.Left()[len(m.Left())-1].ID
	of.Part = engine.PartCapsule
	id, err := m.Create(m.Context(), engine.Container{Name: runner, Owner: of, Network: on, Image: image, Program: []string{program}, Rights: engine.RightsJob, Wall: engine.WallNone,
		Limits: engine.Limits{Processors: engine.Processor, Memory: 1 << 30, Processes: 64, Log: 1 << 20, Stop: 10 * time.Second}})
	m.must(err)
	m.must(m.Start(m.Context(), id))
}

// TestAJobEndsOnlyByTheWordForIt, and the runner is named all the same.
func TestAJobEndsOnlyByTheWordForIt(t *testing.T) {
	onMachine(t, func(m *machine) {
		m.works("linux-2")
		if code, out, errs := m.confirms("--scale-sets", "keep", "--stop-jobs"); code != 0 || !strings.Contains(out, "linux-2 has a job") {
			m.Errorf("it ends with %d, and says %q and\n%s", code, errs, out)
		}
		m.removed(nil)
	})
}

// TestASetThatIsNoLongerOursStays: somebody deleted the one of this instance, and gave its name to another.
// What he wrote there is no order to the terminal.
func TestASetThatIsNoLongerOursStays(t *testing.T) {
	onMachine(t, func(m *machine) {
		m.must(m.client.DeleteScaleSet(m.Context(), m.set.ID))
		var err error
		m.set, err = m.client.MakeSet(m.Context(), 1, m.set.Name, []string{"\x1b[2Jtheirs"})
		m.must(err)
		code, out, errs := m.confirms("--scale-sets", "delete")
		stays := out[max(strings.Index(out, "stay at GitHub"), 0):]
		if code != 0 || !m.hasSet() || !shows(stays, []string{m.set.Name, "theirs"}) || strings.Contains(out, "\x1b") {
			m.Errorf("it ends with %d, GitHub has the set: %t, and it says %q and\n%s", code, m.hasSet(), errs, out)
		}
	})
}

// TestADamagedStateIsStillRemoved by the one command that is shown for it, while its scale sets stay. It says
// how what is lost and has no labels is found. The rest is found by the engine alone, which has to give all,
// and an image that the state still has goes too.
func TestADamagedStateIsStillRemoved(t *testing.T) {
	for _, damaged := range []func(m *machine){func(m *machine) { m.damage("runners") }, (*machine).misspells} {
		onMachine(t, func(m *machine) {
			stays := m.whole()
			damaged(m)
			all := m.engine
			m.engine = func(context.Context) (engine.Engine, error) { return partly{m.Engine}, nil }
			if _, _, errs := m.confirms("--scale-sets", "keep", "--stop-jobs"); !strings.Contains(errs, errPart.Error()) || !strings.Contains(errs, "Nothing was touched") {
				m.Errorf("with a part of what the engine has it says %q", errs)
			}
			m.engine = all
			code, out, errs := m.types(append(m.shown(1)[0], "--stop-jobs")...)
			if code != 0 || !strings.Contains(out, state.ErrDamaged.Error()) ||
				!shows(out, []string{"scale set", "has lost", m.instance}) || !shows(out, []string{"image", "has lost", "`docker image ls`"}) {
				m.Errorf("it ends with %d, and says %q and\n%s", code, errs, out)
			}
			m.removed(stays)
		})
	}
}
