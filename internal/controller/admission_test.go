// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// judged is an admission that runs, with its store and what the pool was told.
type judged struct {
	*testing.T
	*admission
	store *statetest.Store
	end   func() // and wait until it has ended

	mu     sync.Mutex
	opened bool
	turns  int // how many times the pool was told something
	said   bytes.Buffer
}

// judge runs one in a bubble of its own, before any cause has spoken.
func judge(t *testing.T, body func(j *judged)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) { body(judging(t, statetest.New(t))) })
}

func judging(t *testing.T, store *statetest.Store) *judged {
	j := &judged{T: t, store: store}
	j.admission = newAdmission(store.Store, func(open bool) {
		j.mu.Lock()
		defer j.mu.Unlock()
		j.opened = open
		j.turns++
	}, slog.New(slog.NewTextHandler(j, nil)))
	ctx, end := context.WithCancel(t.Context())
	var running sync.WaitGroup
	running.Go(func() { j.admission.Run(ctx) })
	j.end = func() { end(); running.Wait() }
	synctest.Wait()
	return j
}

// restart ends the controller, and gives what the next one begins with.
func (j *judged) restart() *judged {
	j.end()
	return judging(j.T, j.store.Restart())
}

// Write keeps the log.
func (j *judged) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.said.Write(p)
}

func (j *judged) logged(text string) int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return strings.Count(j.said.String(), text)
}

func (j *judged) told() (open bool, turns int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.opened, j.turns
}

// row is what the store has. It keeps moments in whole milliseconds.
func (j *judged) row() state.Host {
	j.Helper()
	var host state.Host
	if err := j.store.View(j.Context(), func(v *state.View) (err error) { host, err = v.Host(); return err }); err != nil {
		j.Fatal(err)
	}
	return host
}

// is judges what the pool was told and what the store has: a code, or none when jobs may start.
func (j *judged) is(when, code string) {
	j.Helper()
	synctest.Wait()
	if open, _ := j.told(); open != (code == "") {
		j.Errorf("%s: that the pool is open is %t", when, open)
	}
	want := state.AdmissionClosed
	if code == "" {
		want = state.AdmissionOpen
	}
	if a := j.row().Admission; a.State != want || a.Code != code {
		j.Errorf("%s: the store has %s with the code %q; want %s with %q", when, a.State, a.Code, want, code)
	}
}

// Yes and No answer to what was asked just now.
func (j *judged) Yes(c cause, holds time.Duration) { j.admission.Yes(c, time.Now(), holds) }
func (j *judged) No(c cause, code, text string)    { j.admission.No(c, time.Now(), code, text) }

// yes has every cause say it, for as long as the test lasts.
func (j *judged) yes() {
	for c := range everyCause {
		j.Yes(cause(c), always)
	}
	synctest.Wait()
}

// passes lets the clock of the bubble go on, with all that is to happen meanwhile.
func passes(d time.Duration) {
	time.Sleep(d) //nolint:forbidigo // in a bubble it moves the simulated clock, and waits for no machine
	synctest.Wait()
}

func TestNoJobBeforeEachCauseSpoke(t *testing.T) {
	t.Parallel()
	for _, order := range [][]cause{
		{causeDisk, causeNetworks, causeIsolation}, {causeIsolation, causeNetworks, causeDisk}, {causeNetworks, causeDisk, causeIsolation},
	} {
		judge(t, func(j *judged) {
			waits := []string{"the disks have not been measured since", "the networks of the machine have not been read since", "the isolation of the jobs has not been checked since"}
			for _, c := range order {
				j.is("before the last one spoke", starting)
				first := waits[slices.IndexFunc(waits, func(text string) bool { return text != "" })]
				if text := j.row().Admission.Message; !strings.Contains(text, first) {
					j.Errorf("it says %q; want %q", text, first)
				}
				j.Yes(c, always)
				waits[c] = ""
			}
			j.is("after the last one", "")
			if j.logged("level=WARN") != 0 || j.logged("no job starts") != 1 {
				j.Errorf("a start with nothing wrong is told as %s", j.said.String())
			}
		})
	}
}

// TestEachCauseClosesTheMachine by itself, before the store is asked and also when it takes nothing.
// The store has it as soon as it takes something again, though nobody speaks any more.
func TestEachCauseClosesTheMachine(t *testing.T) {
	t.Parallel()
	for how, fault := range map[string]statetest.Fault{"the store refuses": statetest.Always(errDisk), "it never answers": statetest.Never()} {
		for c, code := range map[cause]string{causeDisk: diskLow, causeNetworks: networksUnread, causeIsolation: isolationFailed} {
			t.Run(how+"/"+code, func(t *testing.T) {
				judge(t, func(j *judged) {
					j.yes()
					for times := range 2 {
						j.is("after three yes", "")
						mend := j.store.Break(statetest.Writes, fault)
						j.No(c, code, "a reason")
						if open, _ := j.told(); open {
							j.Error("the pool waits for the store")
						}
						passes(time.Hour)
						if n := j.logged("the state does not take"); n != times+1 {
							j.Errorf("a store that takes nothing for the time %d is told %d times", times+1, n)
						}
						if n := j.logged("a reason"); n != times+1 {
							j.Errorf("why no job starts for the time %d is told %d times", times+1, n)
						}
						mend()
						passes(10 * time.Second)
						j.is("once the store is mended", code)
						j.Yes(c, always)
					}
				})
			})
		}
	}
}

// TestAdmissionThatWasNotWrittenStaysClosed, or jobs would start while the store says that none does.
func TestAdmissionThatWasNotWrittenStaysClosed(t *testing.T) {
	t.Parallel()
	for how, fault := range map[string]statetest.Fault{
		"the store refuses": statetest.Always(errDisk), "it never answers": statetest.Never(), "it fails at the end": statetest.Done(1000, errDisk),
	} {
		t.Run(how, func(t *testing.T) {
			judge(t, func(j *judged) {
				mend := j.store.Break(statetest.Writes, fault)
				j.yes()
				passes(time.Hour)
				if open, turns := j.told(); open || turns != 0 {
					j.Errorf("that the pool is open is %t, and it was told so %d times", open, turns)
				}
				mend()
				passes(10 * time.Second)
				j.is("once the store is mended", "")
			})
		})
	}
}

// TestWhatComesDuringTheOpening is the last word, though the store takes that the machine is open.
func TestWhatComesDuringTheOpening(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		comes func(j *judged)
		code  string
	}{
		"a no":                 {func(j *judged) { j.No(causeNetworks, networksUnread, "a reason") }, networksUnread},
		"the end of a yes":     {func(j *judged) { j.Yes(causeNetworks, time.Second); passes(time.Second) }, networksUnread},
		"a stop":               {func(j *judged) { j.Leave() }, stopping},
		"a no, and then a yes": {func(j *judged) { j.No(causeNetworks, networksUnread, "a reason"); j.Yes(causeNetworks, always) }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			judge(t, func(j *judged) {
				held, let := make(chan struct{}), make(chan struct{})
				go func() {
					if err := j.store.View(j.Context(), func(*state.View) error { close(held); <-let; return nil }); err != nil {
						j.Error(err)
					}
				}()
				<-held
				j.yes() // It waits for the store, which one call at a time has.
				tc.comes(j)
				close(let)
				j.is("once the store is free", tc.code)
				want := 0
				if tc.code == "" {
					want = 1
				}
				if _, turns := j.told(); turns != want || j.logged("takes jobs") != want {
					j.Errorf("the pool was told something %d times, and the log has %s", turns, j.said.String())
				}
			})
		})
	}
}

// TestANoThatTheStoreNeverHad keeps no machine closed once its cause says yes. The store has it open
// all the while, so nothing is left to write.
func TestANoThatTheStoreNeverHad(t *testing.T) {
	t.Parallel()
	judge(t, func(j *judged) {
		j.yes()
		mend := j.store.Break(statetest.Writes, statetest.Always(errDisk))
		defer mend()
		j.No(causeNetworks, networksUnread, "a reason")
		passes(time.Minute)
		if open, _ := j.told(); open {
			j.Error("the pool is open after a no")
		}
		j.Yes(causeNetworks, always)
		j.is("after a yes", "")
	})
}

// TestTheFirstCauseIsShown, whichever spoke last, and since when it is the one.
func TestTheFirstCauseIsShown(t *testing.T) {
	t.Parallel()
	judge(t, func(j *judged) {
		j.yes()
		began := time.Now()
		for _, step := range []struct {
			when       string
			say        func()
			code, text string
			since      time.Duration // each step is a minute after the one before
		}{
			{"the last one says no", func() { j.No(causeIsolation, isolationFailed, "memory") }, isolationFailed, "memory", 0},
			{"and one before it", func() { j.No(causeNetworks, networksUnread, "no answer") }, networksUnread, "no answer", time.Minute},
			{"the last one again", func() { j.No(causeIsolation, isolationFailed, "network") }, networksUnread, "no answer", time.Minute},
			{"the first", func() { j.No(causeDisk, diskLow, "9 MiB") }, diskLow, "9 MiB", 3 * time.Minute},
			{"the first with another text", func() { j.No(causeDisk, diskLow, "8 MiB") }, diskLow, "8 MiB", 3 * time.Minute},
			{"another one no more", func() { j.Yes(causeNetworks, always) }, diskLow, "8 MiB", 3 * time.Minute},
			{"the first no more", func() { j.Yes(causeDisk, always) }, isolationFailed, "network", 6 * time.Minute},
			{"the last one with no code", func() { j.No(causeIsolation, "", "a new kernel") }, isolationUnchecked, "a new kernel", 7 * time.Minute},
			{"another one with no code", func() { j.No(causeNetworks, "", "no list") }, networksUnread, "no list", 8 * time.Minute},
			{"the last one no more", func() { j.Yes(causeIsolation, always) }, networksUnread, "no list", 8 * time.Minute},
			{"and none", func() { j.Yes(causeNetworks, always) }, "", "", 10 * time.Minute},
		} {
			step.say()
			j.is(step.when, step.code)
			a := j.row().Admission
			if since := a.ChangedAt.Sub(began.Truncate(time.Millisecond)); a.Message != step.text || since != step.since {
				j.Errorf("%s: it says %q since %s; want %q since %s", step.when, a.Message, since, step.text, step.since)
			}
			passes(time.Minute)
		}
		if _, turns := j.told(); turns != 3 {
			j.Errorf("the pool was told something %d times; want it opened, closed and opened", turns)
		}
	})
}

// TestEachReasonIsLoggedOnce until the machine takes jobs again: also that of a cause behind
// another, which the store does not show, and those of one that gives two by turns.
func TestEachReasonIsLoggedOnce(t *testing.T) {
	t.Parallel()
	judge(t, func(j *judged) {
		j.yes()
		for times := range 2 {
			for range 10 {
				j.No(causeDisk, diskLow, "9 MiB")
				passes(time.Minute)
				j.No(causeNetworks, networksUnread, "no answer")
				passes(time.Minute)
				j.No(causeDisk, diskUnmeasured, "no disk")
				passes(time.Minute)
				j.Yes(causeNetworks, always)
			}
			j.Yes(causeDisk, always)
			j.is("in the end", "")
			for _, text := range []string{"9 MiB", "no answer", "no disk"} {
				if n := j.logged(text); n != times+1 {
					j.Errorf("%q is logged %d times; want %d", text, n, times+1)
				}
			}
			if n := j.logged("this machine takes jobs"); n != times+2 {
				j.Errorf("that it takes jobs is logged %d times; want %d", n, times+2)
			}
		}
	})
}

// TestAYesIsGoodForItsTime, and the pool closes also while the store holds whoever writes.
func TestAYesIsGoodForItsTime(t *testing.T) {
	t.Parallel()
	judge(t, func(j *judged) {
		j.yes()
		passes(50 * 365 * 24 * time.Hour)
		j.is("by a yes that has no end", "")
		j.Yes(causeNetworks, time.Minute)
		passes(59 * time.Second)
		j.Yes(causeNetworks, time.Minute)
		passes(59 * time.Second)
		j.is("while it is said again", "")
		mend := j.store.Break(statetest.Writes, statetest.Never())
		passes(time.Second)
		if open, _ := j.told(); open {
			j.Error("the pool is open by a yes that is too old")
		}
		mend()
		passes(10 * time.Second)
		j.is("after its time", networksUnread)
		if text := j.row().Admission.Message; text != "the networks of the machine have not been read for too long" {
			j.Errorf("it says %q", text)
		}
		j.No(causeNetworks, networksUnread, "a reason")
		j.Yes(causeNetworks, time.Minute)
		j.is("when it is said again", "")
	})
}

// TestAYesThatIsOverOpensNothing: an answer may come once it is too old, and nothing may start by
// it before somebody notices.
func TestAYesThatIsOverOpensNothing(t *testing.T) {
	t.Parallel()
	judge(t, func(j *judged) {
		over := func() { j.admission.Yes(causeDisk, time.Now().Add(-time.Minute), time.Minute) }
		j.yes()
		passes(time.Hour)
		over()
		if open, _ := j.told(); open {
			j.Error("the pool is open by a yes that is over")
		}
		j.is("after it", diskUnmeasured)
		j.No(causeDisk, diskLow, "9 MiB")
		j.is("after a no", diskLow)
		passes(time.Hour)
		over()
		j.is("after another one", diskUnmeasured)
		if _, turns := j.told(); turns != 2 {
			j.Errorf("the pool was told something %d times; want it opened and closed", turns)
		}
	})
}

// TestTheAnswerToAnOlderQuestionUndoesNothing, when it comes after that to a newer one.
func TestTheAnswerToAnOlderQuestionUndoesNothing(t *testing.T) {
	t.Parallel()
	judge(t, func(j *judged) {
		j.yes()
		older := time.Now()
		passes(time.Second)
		j.No(causeNetworks, networksUnread, "no answer")
		j.admission.Yes(causeNetworks, older, always)
		j.is("a no, and then a yes that is older", networksUnread)
		older = time.Now()
		passes(time.Second)
		j.Yes(causeNetworks, time.Minute)
		j.admission.No(causeNetworks, older, networksUnread, "no answer")
		j.is("a yes, and then a no that is older", "")
		passes(time.Minute)
		j.is("once the yes is over", networksUnread)
	})
}
