// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// mistake is a variable with which the client of a later Docker reaches none, and tooOld is what the helper
// says of it. With the file daemonJSON no Docker begins.
var mistake = []config.Variable{{Name: "DOCKER_API_VERSION", Value: "1.20"}}

const (
	tooOld     = "a job cannot make an image: docker import: exit status 1: Error response from daemon: client version 1.20 is too old"
	daemonJSON = "/etc/docker/daemon.json"
)

func mistaken(o protocol.Order) (w protocol.Word) {
	switch {
	case slices.Contains(o.AllVariables(), "DOCKER_API_VERSION=1.20"):
		w = failed(tooOld)
	case slices.ContainsFunc(o.Files, func(one protocol.File) bool { return one.To == daemonJSON }):
		w = failed("Docker ended before it answered: exit status 1: unable to configure the Docker daemon with file " + daemonJSON)
	}
	return w
}

// sharing are profiles that name one image, each with a scale set of its own.
func (s *stand) sharing(names ...string) *config.File {
	s.Helper()
	f := s.asked()
	p := f.Profiles[0]
	f.Profiles, f.Targets[0].Profiles = nil, names
	for _, name := range names {
		p.Name, p.Labels = name, nil
		f.Profiles = append(f.Profiles, p)
	}
	return f
}

// TestAProfileThatSpoilsItsJobsClosesAlone: the row of its set and the log say which one it is and what
// Docker said, and the image serves the other profile. The row has the name of the profile in the capitals
// of before. Once the profile is corrected the row says the same until the next controller has tried it, which
// checks its machine meanwhile, and then its jobs begin.
func TestAProfileThatSpoilsItsJobsClosesAlone(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.tries = mistaken
		f := s.sharing("Linux", "other")
		p := s.run(s.parts(f))
		s.pass(5 * time.Minute)
		p.leaves()
		f.Profiles[0].Name, f.Targets[0].Profiles[0] = "linux", "linux"
		f.Profiles[0].Env = mistake
		p = s.run(s.parts(f))
		waits, beside := s.runs(time.Minute, "linux"), s.runs(time.Minute, "other")
		s.pass(5 * time.Minute)
		linux, node := s.sets()[0], s.sets()[1]
		if e := linux.ErrorInfo; e.Code != configInvalid || !strings.Contains(e.Message, "the profile linux ") || !strings.Contains(e.Message, tooOld) {
			s.Errorf("its row says %+v", e)
		}
		if n := strings.Count(s.logged(), tooOld); n != 1 {
			s.Errorf("the log says it %d times: %s", n, s.logged())
		}
		if node.ErrorInfo.Code != "" || !s.succeeded(beside) || !s.github.Job(waits).Assigned.IsZero() {
			s.Errorf("the row of the other says %+v, and the jobs are %+v and %+v", node.ErrorInfo, s.github.Job(waits), s.github.Job(beside))
		}
		p.leaves()
		f.Profiles[0].Env = nil
		s.slow = 2 * time.Minute
		p = s.run(s.parts(f))
		s.pass(90 * time.Second)
		if is := s.admitted(); is.State != state.AdmissionOpen {
			s.Errorf("the check of the machine waits for that try: %+v", is)
		}
		if e := s.errorOf(linux); e != linux.ErrorInfo {
			s.Errorf("before the next controller tried it its row says %+v, and it said %+v", e, linux.ErrorInfo)
		}
		s.until("its job ended", func() bool { return s.succeeded(waits) })
		if e := s.errorOf(linux); e.Code != "" {
			s.Errorf("once a job works with it its row says %+v", e)
		}
		p.leaves()
	})
}

// TestAProfileAtFaultHoldsUpNoJobOfAnother: Runpool is started again with a wrong file in one, while a long job
// leaves less room free than that profile asks for. No room is kept for it, neither at once nor for its later
// tries, and it is what a person is told.
func TestAProfileAtFaultHoldsUpNoJobOfAnother(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.guided()
		s.tries = mistaken
		f := s.sharing("small", "middle", "large")
		f.Profiles[0].CPU, f.Profiles[1].CPU, f.Profiles[2].CPU = 1e9, 3e9, 5e9 // of seven
		p := s.run(s.parts(f))
		s.pass(5 * time.Minute)
		long := s.runs(5*time.Hour, "large")
		s.pass(time.Minute)
		p.leaves()
		s.files = map[string]config.Files{"middle": {Contents: []config.Content{{Path: daemonJSON, Data: secret.Hide("{")}}}}
		p = s.run(s.parts(f))
		for _, later := range []time.Duration{time.Second, 20 * time.Minute, 2 * time.Hour} {
			s.pass(later)
			next := s.runs(time.Second, "small")
			s.pass(time.Minute)
			if !s.succeeded(next) || !s.github.Job(long).Ended.IsZero() {
				s.Errorf("after %s the jobs are %+v and %+v", later, s.github.Job(next), s.github.Job(long))
			}
		}
		if told := s.needs(true); len(told) != 1 || told[0].Code != configInvalid || told[0].About != "middle" {
			s.Errorf("it tells %+v", told)
		}
		p.leaves()
	})
}

// TestAnImageThatServesOneProfileAlone, since that one gives what the image lacks: the row of the other says
// so, and goes on saying it while the next controller cannot try it, and until it has tried both. Once neither
// gives it, the image alone is what is wrong.
func TestAnImageThatServesOneProfileAlone(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		const path = "PATH=/opt/docker:/usr/bin"
		s.slow = time.Minute
		s.tries = func(o protocol.Order) (w protocol.Word) {
			if !slices.Contains(o.AllVariables(), path) {
				w = lacking
			}
			return w
		}
		f := s.sharing("bare", "gives")
		f.Profiles[1].Env = []config.Variable{{Name: "PATH", Value: strings.TrimPrefix(path, "PATH=")}}
		p := s.run(s.parts(f))
		s.pass(5 * time.Minute)
		bare, gives := s.sets()[0], s.sets()[1]
		if e := bare.ErrorInfo; gives.ErrorInfo.Code != "" || e.Code != configInvalid || !strings.Contains(e.Message, "another profile") || !strings.Contains(e.Message, "the program dockerd") {
			s.Errorf("their rows say %+v and %+v", e, gives.ErrorInfo)
		}
		if told := s.needs(true); len(told) != 1 || told[0].About != "bare" {
			s.Errorf("it tells %+v", told)
		}
		p.leaves()
		mend := s.engine.Break(enginetest.Create, enginetest.Always(errors.New("no space")))
		p = s.run(s.parts(f))
		s.pass(20 * time.Minute)
		mend()
		s.pass(time.Hour)
		if e := s.errorOf(bare); e != bare.ErrorInfo {
			s.Errorf("the next controller has its row say %+v, and it said %+v", e, bare.ErrorInfo)
		}
		p.leaves()
		f.Profiles[1].Env = nil
		p = s.run(s.parts(f))
		s.pass(5 * time.Minute)
		if told := s.needs(true); len(told) != 1 || told[0].Code != runnerimage.ImageRefused {
			s.Errorf("of an image that serves none it tells %+v", told)
		}
		p.leaves()
	})
}

// trier is a machine on which each try takes a minute.
type trier struct {
	*insides
	were  []string
	full  bool // it has no room to spare
	fails func(size int64, plain bool) error
}

// trier has the insides of some profiles, each larger than the one before. The first two give the same to
// their jobs, the next ones another variable, a file, that file as a program and fewer processes, and the last
// one gives nothing.
func (s *stand) trier() *trier {
	small, large, varied, filed := sized("small", 1), sized("large", 2), sized("varied", 3), sized("filed", 4)
	small.Env, varied.Env = []config.Variable{{Name: "TOOL", Value: "one"}}, []config.Variable{{Name: "TOOL", Value: "two"}}
	program, few := sized("program", 5), sized("few", 6)
	large.Env, filed.Env, program.Env, few.Env, few.PIDs = small.Env, small.Env, small.Env, small.Env, 512
	s.files["filed"] = config.Files{Contents: []config.Content{{Path: "/etc/tool", Data: secret.Hide("one")}}}
	s.files["program"] = config.Files{Contents: []config.Content{{Path: "/etc/tool", Data: secret.Hide("one"), Execute: true}}}
	all := []config.Profile{small, large, varied, filed, program, few, sized("bare", 7)}
	m := &trier{insides: (&controller{jobs: s.jobs(all...)}).newInsides(all), fails: func(int64, bool) error { return nil }}
	m.never = func(runners.Resources) string { return "" }
	m.try = func(_ context.Context, t runners.Trial, plain bool) (string, error) {
		if t.Spare && m.full {
			return "", runners.ErrNoRoom
		}
		what := map[bool]string{false: "as it is", true: "plain"}[plain]
		m.were = append(m.were, fmt.Sprintf("%s of %d %s", t.Profile, t.Size.MemoryBytes, what))
		time.Sleep(time.Minute) //nolint:forbidigo // in a bubble it moves the simulated clock, and waits for no machine
		return "2.339.1", m.fails(t.Size.MemoryBytes, plain)
	}
	return m
}

// as checks an image as a profile.
func (m *trier) as(s *stand, profile, digest string) error {
	_, err := m.check(s.Context(), profile, runnerimage.Image{Reference: java, Digest: digest}, engine.Image{})
	return err
}

// TestWhoseFaultItIs that no job works in an image as a profile. It is of the profile only when its capsule
// said so and one with nothing of the profile works now. That one worked before says nothing.
func TestWhoseFaultItIs(t *testing.T) {
	t.Parallel()
	says, hangs := fmt.Errorf("%w: %s", capsule.ErrUnready, tooOld), errors.New("no network could be made")
	lacks := fmt.Errorf("%w: %w: dockerd", runners.ErrUnfit, capsule.ErrUnready)
	for name, c := range map[string]struct {
		with, without error
		files         config.Files
		never         string // fits, and why
		is            error  // or neither of the two
		tried         int
	}{
		"of the profile":                {with: says, is: runnerimage.ErrProfile, tried: 2},
		"of the profile, by a program":  {with: lacks, is: runnerimage.ErrProfile, tried: 2},
		"of the image":                  {with: lacks, without: lacks, is: runnerimage.ErrUnfit, tried: 2},
		"of the machine":                {with: says, without: hangs, tried: 2},
		"of an engine that failed once": {with: hangs, tried: 1},
		"of a file that cannot be read": {files: wrong, is: runnerimage.ErrProfile},
		"of a size that never fits":     {never: "it takes 9 processors, and jobs may have 7", is: runnerimage.ErrProfile},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.files = map[string]config.Files{"small": c.files}
				m := s.trier()
				with, without := says, error(nil)
				m.fails = func(_ int64, plain bool) error {
					if plain {
						return without
					}
					return with
				}
				if err := m.as(s, "small", "1"); !errors.Is(err, runnerimage.ErrProfile) {
					s.Errorf("at first it gives %v", err)
				}
				m.were, with, without = nil, c.with, c.without
				m.never = func(runners.Resources) string { return c.never }
				err := m.as(s, "small", "1")
				if err == nil || errors.Is(err, runnerimage.ErrProfile) != errors.Is(c.is, runnerimage.ErrProfile) || errors.Is(err, runnerimage.ErrUnfit) != errors.Is(c.is, runnerimage.ErrUnfit) {
					s.Errorf("it gives %v", err)
				}
				if len(m.were) != c.tried {
					s.Errorf("the tries were %q", m.were)
				}
			})
		})
	}
}

// TestATryTakesLittleOfTheMachine, since it holds the jobs up: what worked is not tried again for the same, also
// when it is asked for at once, and a try has the least size of any profile. What does not work there may need more, so the
// next try of it has the size of its own while that is free, and says nothing of a smaller one. More room
// does not bring what an image lacks, nor mend the engine. What worked is tried again after a day, when an
// image that failed since comes back.
func TestATryTakesLittleOfTheMachine(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.files = map[string]config.Files{}
		m := s.trier()
		tries := func(digest string, profiles []string, fails bool, want ...string) {
			s.Helper()
			var all sync.WaitGroup
			for _, one := range profiles {
				all.Go(func() {
					if err := m.as(s, one, digest); (err != nil) != fails {
						s.Errorf("as %s it gives %v", one, err)
					}
				})
				synctest.Wait() // so that they come in this order
			}
			all.Wait()
			if !slices.Equal(m.were, want) {
				s.Errorf("the tries were %q, want %q", m.were, want)
			}
			m.were = nil
		}
		tries("1", []string{"small", "large", "varied", "filed", "program", "few", "small"}, false,
			"small of 1 as it is", "varied of 1 as it is", "filed of 1 as it is", "program of 1 as it is", "few of 1 as it is")
		tries("2", []string{"large"}, false, "large of 1 as it is")
		s.pass(24 * time.Hour)
		tries("1", []string{"large"}, false, "large of 1 as it is")
		none := fmt.Errorf("%w: Docker does not begin", capsule.ErrUnready)
		m.fails = func(size int64, _ bool) error { return map[bool]error{true: none}[size < 2] }
		tries("3", []string{"large"}, true, "large of 1 as it is", "large of 1 plain")
		m.full = true
		tries("3", []string{"large"}, true, "large of 1 as it is", "large of 1 plain")
		m.full = false
		tries("3", []string{"large"}, false, "large of 2 as it is")
		tries("3", []string{"small"}, true, "small of 1 as it is", "small of 1 plain")
		m.fails = func(_ int64, plain bool) error { return map[bool]error{false: none}[plain] }
		tries("4", []string{"varied"}, true, "varied of 1 as it is", "varied of 1 plain")
		tries("4", []string{"varied"}, true, "varied of 3 as it is", "varied of 1 plain")
		m.fails = func(int64, bool) error { return fmt.Errorf("%w: %w: dockerd", runners.ErrUnfit, capsule.ErrUnready) }
		tries("5", []string{"large"}, true, "large of 1 as it is", "large of 1 plain")
		tries("5", []string{"large"}, true, "large of 1 as it is", "large of 1 plain")
		tries("6", []string{"bare"}, true, "bare of 1 plain")
		m.fails = func(int64, bool) error { return errors.New("no network could be made") }
		tries("7", []string{"large"}, true, "large of 1 as it is")
		tries("7", []string{"large"}, true, "large of 1 as it is")
	})
}
