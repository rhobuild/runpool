// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runner_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/runner"
)

const credential = "the-credential-of-one-run"

// stand is an engine whose registry has an image of a runner, and what was told of it.
type stand struct {
	*testing.T
	*enginetest.Engine
	image string
	told  []string
}

// bubble runs a test on a simulated clock, with a runner that does what a program does.
func bubble(t *testing.T, does enginetest.Program, body func(*stand)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		s := &stand{T: t, Engine: enginetest.New(t, enginetest.Machine())}
		s.image = s.publish("runner", "/home/runner", does)
		body(s)
	})
}

func (s *stand) publish(user, folder string, does enginetest.Program) string {
	return s.Publish("registry.test/runner:1", engine.Image{Architecture: "amd64", User: user, Folder: folder,
		Variables: []string{"ImageOS=of a test", "ACTIONS_RUNNER_PRINT_LOG_TO_STDOUT=1"}},
		map[string]enginetest.Program{"/bin/bash": does}, nil)
}

// on is the place of an engine that may do some things in another way than the one of s.
func (s *stand) on(e runner.Engine) *runner.Place {
	return runner.On(e, func(line string) { s.told = append(s.told, line) })
}

// open gives a place that is ready.
func (s *stand) open(e runner.Engine) *runner.Place {
	s.Helper()
	p := s.on(e)
	if err := p.Open(s.Context(), s.image); err != nil {
		s.Fatal(err)
	}
	return p
}

// starts gives a place with one runner at its work.
func (s *stand) starts(name string) *runner.Place {
	s.Helper()
	p := s.open(s)
	if err := p.Start(s.Context(), func() {}, name, secret.Hide(credential)); err != nil {
		s.Fatal(err)
	}
	return p
}

// closed closes a place, on which nothing of the runners has to be left.
func (s *stand) closed(p *runner.Place) error {
	s.Helper()
	err := p.Close(s.Context())
	if left := s.Left(); len(left) > 0 {
		s.Errorf("it left %+v", left)
	}
	return err
}

// takes gives what came by the input of a runner.
func takes(p enginetest.Process) string {
	in := bufio.NewScanner(p.In)
	in.Scan()
	return in.Text()
}

// works is a runner that takes its credential and goes on.
func works(ctx context.Context, p enginetest.Process) int {
	takes(p)
	<-ctx.Done()
	return 0
}

func TestTheCredentialGoesByTheInputAlone(t *testing.T) {
	came := make(chan string, 1)
	bubble(t, func(ctx context.Context, p enginetest.Process) int { came <- takes(p); <-ctx.Done(); return 0 }, func(s *stand) {
		p := s.starts("one")
		if got := <-came; got != credential {
			s.Errorf("the runner was given %q", got)
		}
		if seen := fmt.Sprintf("%#v %+v %+v", s.Made(), s.Left(), p); strings.Contains(seen, credential) {
			s.Errorf("whoever asks the engine sees the credential: %s", seen)
		}
	})
}

func TestARunnerWithNoCredentialIsNotStarted(t *testing.T) {
	bubble(t, works, func(s *stand) {
		if err := s.open(s).Start(s.Context(), func() {}, "one", secret.Text{}); err == nil || len(s.Made()) > 0 {
			s.Errorf("it gave %v and made %d containers", err, len(s.Made()))
		}
	})
}

// Runners of one place work at once, as two jobs that wait need.
func TestTwoRunnersAreApart(t *testing.T) {
	bubble(t, works, func(s *stand) {
		p := s.starts("one")
		if err := p.Start(s.Context(), func() {}, "two", secret.Hide(credential)); err != nil {
			s.Fatal(err)
		}
		if err := p.Start(s.Context(), func() {}, "two", secret.Hide(credential)); !errors.Is(err, engine.ErrAlreadyExists) {
			s.Errorf("a second runner of one name gave %v", err)
		}
		if err := s.closed(p); err != nil {
			s.Error(err)
		}
	})
}

// A call that was ended leaves its runners at work, and the next one begins with none.
func TestWhatAnEarlierCallLeftIsToldAndRemoved(t *testing.T) {
	bubble(t, works, func(s *stand) {
		s.starts("forgotten")
		other := engine.Owner{Instance: "of-somebody", Part: engine.PartUplink}
		s.Place(engine.KindNetwork, "of-somebody", other.Labels())
		if said := strings.Join(s.told, "\n"); strings.Contains(said, "removed") {
			s.Errorf("with nothing left it told %q", said)
		}
		s.starts("one")
		if said := strings.Join(s.told, "\n"); !strings.Contains(said, "container forgotten") || !strings.Contains(said, "network ") {
			s.Errorf("of what was left it told %q", said)
		}
		names := map[string]bool{}
		for _, one := range s.Left() {
			names[one.Name] = true
		}
		if names["forgotten"] || !names["one"] || !names["of-somebody"] {
			s.Errorf("after it there is %v", names)
		}
	})
}

// kept is an engine that says that it removed what it did not.
type kept struct{ *enginetest.Engine }

func (kept) Remove(context.Context, engine.Object) error { return nil }

func TestWhatStaysIsAnError(t *testing.T) {
	gone := errors.New("the engine is lost")
	for name, test := range map[string]struct {
		on   func(*stand) runner.Engine
		says string
	}{
		"it is refused": {func(s *stand) runner.Engine { s.Break(enginetest.Remove, enginetest.Always(gone)); return s }, gone.Error()},
		"it is not so":  {func(s *stand) runner.Engine { return kept{s.Engine} }, "container one"},
		"nobody knows":  {func(s *stand) runner.Engine { s.Break(enginetest.Owned, enginetest.Always(gone)); return s }, gone.Error()},
		"nobody knows after": {func(s *stand) runner.Engine {
			s.Break(enginetest.Owned, enginetest.Always(gone).After(1))
			return s
		}, gone.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, works, func(s *stand) {
				s.starts("one")
				p := s.on(test.on(s))
				if err := p.Close(s.Context()); err == nil || !strings.Contains(err.Error(), test.says) {
					s.Errorf("it gave %v", err)
				}
				if err := p.Open(s.Context(), s.image); err == nil {
					s.Error("runners start beside those that stay")
				}
			})
		})
	}
}

// A registry that fails for a moment is asked again, and one that has no such image ends
// it before any job waits.
func TestTheImageIsBroughtBeforeARunner(t *testing.T) {
	busy := errors.New("the registry is busy")
	for name, test := range map[string]struct {
		times int
		takes time.Duration
		is    bool
	}{"at once": {0, 0, true}, "the third time": {2, 20 * time.Second, true}, "never": {3, 20 * time.Second, false}} {
		t.Run(name, func(t *testing.T) {
			bubble(t, nil, func(s *stand) {
				if test.times > 0 {
					s.Break(enginetest.Pull, enginetest.Times(test.times, busy))
				}
				began, p := time.Now(), s.on(s)
				err := p.Open(s.Context(), s.image)
				if (err == nil) != test.is || !test.is && !errors.Is(err, busy) || time.Since(began) != test.takes {
					s.Errorf("after %s it gave %v", time.Since(began), err)
				}
				if err := s.closed(p); err != nil {
					s.Error(err)
				}
			})
		})
	}
}

func TestAnImageOfNoRunnerIsRefused(t *testing.T) {
	bubble(t, nil, func(s *stand) {
		for _, of := range []string{s.publish("", "/home/runner", nil), s.publish("runner", "", nil)} {
			if err := s.on(s).Open(s.Context(), of); err == nil || !strings.Contains(err.Error(), of) {
				s.Errorf("it gave %v", err)
			}
		}
	})
}

// Whatever call of the engine fails, no place is given for one that is ready, and no runner
// for one that works. What was made all the same leaves.
func TestARunnerThatDidNotStartIsAnError(t *testing.T) {
	refused := errors.New("the engine refuses")
	for _, call := range []enginetest.Call{enginetest.Facts, enginetest.Uplink, enginetest.Create, enginetest.Start, enginetest.Input} {
		t.Run(string(call), func(t *testing.T) {
			bubble(t, works, func(s *stand) {
				s.Break(call, enginetest.Done(1, refused))
				p := s.on(s)
				err := p.Open(s.Context(), s.image)
				if ready := call != enginetest.Facts && call != enginetest.Uplink; ready != (err == nil) {
					s.Fatalf("the place is ready: %t, and it gave %v", ready, err)
				} else if ready {
					err = p.Start(s.Context(), func() {}, "one", secret.Hide(credential))
				}
				if !errors.Is(err, refused) {
					s.Errorf("it gave %v", err)
				}
				if err := s.closed(p); err != nil {
					s.Error(err)
				}
			})
		})
	}
}

// The program that starts is one that the image has, by the user and in the folder that
// it names, and on a network from which it reaches GitHub. It gets the rights that the
// change of the user takes, and has none of them once it runs.
func TestTheRunnerIsTheOneOfItsImage(t *testing.T) {
	bubble(t, nil, func(s *stand) {
		s.image = s.publish("somebody", "/opt/its folder", works)
		s.starts("one")
		made := s.Made()[0]
		if out, err := s.Uplink(s.Context(), made.Owner.Instance); err != nil || made.Network != out.ID {
			s.Errorf("it is on the network %q, %v", made.Network, err)
		}
		if made.Rights != engine.RightsJob {
			s.Errorf("with the rights %q nobody becomes the user of the image", made.Rights)
		}
		for _, one := range []string{
			"--reuid=somebody", "--regid=somebody", "--init-groups", "--no-new-privs", "--reset-env",
			"/opt/its folder", "/opt/its folder/bin/Runner.Listener",
		} {
			if !slices.Contains(made.Program, one) {
				s.Errorf("%q is not in %q", one, made.Program)
			}
		}
	})
}
