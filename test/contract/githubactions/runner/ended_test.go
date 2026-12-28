// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runner_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/runner"
)

// after is a runner that takes its credential, writes some lines and ends a second later.
func after(code int, lines ...string) enginetest.Program {
	return func(_ context.Context, p enginetest.Process) int {
		takes(p)
		for _, line := range lines {
			fmt.Fprintln(p.Out, line)
		}
		synctest.Sleep(time.Second)
		return code
	}
}

// waits starts a runner for a work that waits for an hour, and gives how long it did, what
// was told of the runner and with which error the place closed.
func (s *stand) waits(e runner.Engine) (lasted time.Duration, how string, err error) {
	s.Helper()
	p := s.open(e)
	work, stop := context.WithTimeout(s.Context(), time.Hour)
	defer stop()
	began := time.Now()
	if err := p.Start(work, stop, "one", secret.Hide(credential)); err != nil {
		s.Fatal(err)
	}
	<-work.Done()
	lasted, s.told = time.Since(began), nil
	err = s.closed(p)
	return lasted, strings.Join(s.told, "\n"), err
}

// has is the line that GitHub's runner writes when it has a job.
const has = "2026-12-28 10:00:00Z: Running job: probe"

// Whoever waits for a job hears no more of it once its runner failed, or ended well and had
// none: GitHub's runner does that when its registration is gone. So he waits no longer than
// the runner lives, and the reason is told whatever he was doing.
func TestAWorkEndsWithTheRunnerThatBringsNothing(t *testing.T) {
	for name, test := range map[string]struct {
		does  enginetest.Program
		lasts time.Duration
		fails bool
		says  string
	}{
		"it did its job": {after(0, has, "Job probe completed with result: Succeeded"), time.Hour, false,
			"the runner one ended with 0 after 1s and wrote last:\n" + has + "\nJob probe completed with result: Succeeded"},
		"it had none": {after(0, "The token has been revoked. Shutting down."), time.Second, true,
			"the runner one ended with 0 after 1s, had no job and wrote last:\nThe token has been revoked. Shutting down."},
		"it failed before": {after(1, "Not configured."), time.Second, true, "the runner one ended with 1 after 1s, had no job and wrote last:\nNot configured."},
		"it failed in it":  {after(1, has), time.Second, true, "the runner one ended with 1 after 1s and wrote last:\n" + has},
		"it said nothing":  {after(3), time.Second, true, "the runner one ended with 3 after 1s, had no job and wrote nothing"},
		"it still waits": {func(ctx context.Context, p enginetest.Process) int {
			fmt.Fprintln(p.Out, "Listening for Jobs")
			return works(ctx, p)
		}, time.Hour, false, "the runner one still ran after 1h0m0s, had no job and wrote last:\nListening for Jobs"},
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, test.does, func(s *stand) {
				lasted, how, err := s.waits(s)
				if test.fails == (err == nil) {
					s.Fatalf("it told %q and gave %v", how, err)
				}
				if test.fails {
					how = err.Error()
				}
				if lasted != test.lasts || how != test.says {
					s.Errorf("the work waited %s, and it says %q", lasted, how)
				}
			})
		})
	}
}

// The first runner may fail while the second one is made. That call says only that the work
// was stopped, and the reason is told all the same.
func TestTheReasonIsToldWhateverTheWorkDid(t *testing.T) {
	bubble(t, after(7, "why"), func(s *stand) {
		p := s.open(s)
		work, stop := context.WithCancel(s.Context())
		if err := p.Start(work, stop, "first", secret.Hide(credential)); err != nil {
			s.Fatal(err)
		}
		<-work.Done()
		if err := p.Start(work, stop, "second", secret.Hide(credential)); !errors.Is(err, context.Canceled) {
			s.Errorf("the second one gave %v", err)
		}
		if err := s.closed(p); err == nil || err.Error() != "the runner first ended with 7 after 1s, had no job and wrote last:\nwhy" {
			s.Errorf("it gave %v", err)
		}
	})
}

func TestEachRunnerIsTold(t *testing.T) {
	bubble(t, func(ctx context.Context, p enginetest.Process) int {
		if takes(p) == "wrong" {
			return 7
		}
		<-ctx.Done()
		return 0
	}, func(s *stand) {
		p := s.open(s)
		for name, with := range map[string]string{"first": "wrong", "second": credential} {
			if err := p.Start(s.Context(), func() {}, name, secret.Hide(with)); err != nil {
				s.Fatal(err)
			}
		}
		synctest.Wait()
		s.told = nil
		err := s.closed(p)
		if err == nil || !strings.HasPrefix(err.Error(), "the runner first ended with 7") || len(s.told) != 1 || !strings.HasPrefix(s.told[0], "the runner second still ran") {
			s.Errorf("it told %q and gave %v", s.told, err)
		}
	})
}

// Neither what stays of a runner nor why it failed takes the place of the other.
func TestAFailureIsToldBesideWhatStays(t *testing.T) {
	bubble(t, after(7), func(s *stand) {
		p, lost := s.starts("one"), errors.New("the engine is lost")
		synctest.Sleep(2 * time.Second)
		s.Break(enginetest.Remove, enginetest.Always(lost))
		if err := p.Close(s.Context()); !errors.Is(err, lost) || !strings.Contains(err.Error(), "the runner one ended with 7 after 1s") {
			s.Errorf("it gave %v", err)
		}
	})
}

// What a runner wrote goes to a public log, so it has none of what opens anything.
func TestWhatARunnerWroteHasNoSecret(t *testing.T) {
	part, older := strings.Repeat("aB3+/x_-", 8), "ghs_"+strings.Repeat("aB3", 12)
	bubble(t, func(_ context.Context, p enginetest.Process) int {
		given := takes(p)
		for i := range 100 {
			fmt.Fprintf(p.Out, "line %d.\n", i)
		}
		fmt.Fprintf(p.Out, "refused: %s, with %s and %s.\n", given, part, older)
		return 7
	}, func(s *stand) {
		_, _, err := s.waits(s)
		if err == nil {
			s.Fatal("a runner that failed closes well")
		}
		said := err.Error()
		for text, want := range map[string]bool{
			"refused: [hidden], with [hidden] and [hidden].": true, "line 99.": true, "line 71.": true, "line 70.": false,
			credential: false, part[:30]: false, older[:30]: false,
		} {
			if strings.Contains(said, text) != want {
				s.Errorf("%q is in it = %t: %s", text, !want, said)
			}
		}
	})
}

// quick is an engine whose containers do what they can before their start is answered.
type quick struct{ *enginetest.Engine }

func (e quick) Start(ctx context.Context, id string) error {
	defer synctest.Wait()
	return e.Engine.Start(ctx, id)
}

// One whose image lacks what starts it ends before it reads anything, and a pipe that
// broke says nothing of why.
func TestARunnerThatDiesBeforeItsCredentialIsToldWithItsReason(t *testing.T) {
	bubble(t, func(_ context.Context, p enginetest.Process) int {
		fmt.Fprintln(p.Out, "setpriv: there is no such user")
		return 127
	}, func(s *stand) {
		p := s.open(quick{s.Engine})
		if err := p.Start(s.Context(), func() {}, "one", secret.Hide(credential)); err == nil {
			s.Error("a runner that ended was given for one that works")
		}
		if err := s.closed(p); err == nil || !strings.Contains(err.Error(), "ended with 127") || !strings.Contains(err.Error(), "no such user") {
			s.Errorf("it gives no reason: %v", err)
		}
	})
}

// A line that does not fit is not shown, since a part of a secret may be in it, and the
// error says that something is missing.
func TestAFloodIsCounted(t *testing.T) {
	bubble(t, after(1, "before", strings.Repeat("a b ", 2<<10), "after"), func(s *stand) {
		if _, _, err := s.waits(s); err == nil || !strings.HasSuffix(err.Error(), "wrote last:\nbefore\nafter\n(8193 bytes more, in lines too long to tell)") {
			s.Errorf("it gave %v", err)
		}
	})
}

// A runner that fills what the engine keeps of it is told by its last lines all the same.
func TestTheEndOfAFullLogIsTold(t *testing.T) {
	wrote := make([]string, 1101) // the last begins below a mebibyte and ends above it
	for i := range wrote {
		wrote[i] = fmt.Sprintf("%04d%s", i, strings.Repeat(" of", 316))
	}
	bubble(t, after(1, wrote...), func(s *stand) {
		if _, _, err := s.waits(s); err == nil || !strings.HasSuffix(err.Error(), "\n"+wrote[len(wrote)-1]) {
			s.Errorf("it gave %v", err)
		}
	})
}

// lacking is an engine whose kernel ended the runner.
type lacking struct{ *enginetest.Engine }

func (e lacking) State(ctx context.Context, id string) (engine.State, error) {
	state, err := e.Engine.State(ctx, id)
	state.Code, state.OutOfMemory = 137, true
	return state, err
}

func TestTheWantOfMemoryIsNamed(t *testing.T) {
	bubble(t, after(1, has), func(s *stand) {
		if _, _, err := s.waits(lacking{s.Engine}); err == nil || !strings.HasPrefix(err.Error(), "the runner one ended with 137 after 1s, lacked memory and wrote last:") {
			s.Errorf("it gave %v", err)
		}
	})
}

// Nobody waits for a runner that nobody can look at any more, and it did not end well.
func TestTheEndThatIsNotSeenIsAnError(t *testing.T) {
	lost := errors.New("the engine is lost")
	for name, test := range map[string]struct {
		call  enginetest.Call
		fault enginetest.Fault
		does  enginetest.Program
		lasts time.Duration
		says  string
	}{
		"nobody waits":      {enginetest.Wait, enginetest.Always(lost), works, 0, "the work was stopped with the runner one: "},
		"nobody reads":      {enginetest.Output, enginetest.Always(lost), after(0, has), time.Second, "the runner one ended with 0 after 1s, and what it wrote was not read: "},
		"Close alone reads": {enginetest.Output, enginetest.Times(1, lost), after(0, has), time.Second, "the work was stopped with the runner one: "},
		"nobody looks":      {enginetest.State, enginetest.Always(lost), after(0, has), time.Hour, "look at the runner one: "},
		"nobody stops it":   {enginetest.Stop, enginetest.Always(lost), works, time.Hour, "look at the runner one: "},
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, test.does, func(s *stand) {
				s.Break(test.call, test.fault)
				lasted, how, err := s.waits(s)
				if lasted != test.lasts || !errors.Is(err, lost) || !strings.HasPrefix(err.Error(), test.says) {
					s.Errorf("the work waited %s, it told %q and gave %v", lasted, how, err)
				}
			})
		})
	}
}
