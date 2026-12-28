// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestATrialThatCanNeverRunIsRefusedAtOnce, before the book is asked: one that is refused there each
// time would have room kept for it for as long as somebody waits.
func TestATrialThatCanNeverRunIsRefusedAtOnce(t *testing.T) {
	for name, wrong := range map[string]func(b *bench, one *Trial){
		"larger than the machine": func(_ *bench, one *Trial) { one.Size = cores(3) },
		"a reserve not known":     func(b *bench, _ *Trial) { b.Swap, b.Reserve.SwapBytes = errDisk, 1<<30 },
		"no processors":           func(_ *bench, one *Trial) { one.Size.NanoCPUs = 0 },
		"no memory":               func(_ *bench, one *Trial) { one.Size.MemoryBytes = 0 },
		"less than no swap":       func(_ *bench, one *Trial) { one.Size.SwapBytes = -1 },
		"no profile":              func(_ *bench, one *Trial) { one.Profile = "" },
		"no time":                 func(_ *bench, one *Trial) { one.Lasts = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			play(t, 2, func(b *bench) {
				one := Trial{Profile: "java", Size: cores(1), Lasts: time.Minute, Run: func(context.Context, Runner) error { return nil }}
				wrong(b, &one)
				b.run()
				ctx, leave := context.WithTimeout(b.Context(), time.Hour)
				defer leave()
				began := time.Now()
				if err := b.Probe(ctx, one); err == nil || time.Since(began) != 0 || b.book.changes() != 0 {
					t.Errorf("after %s it gave %v, and the book was asked %d times", time.Since(began), err, b.book.changes())
				}
			})
		})
	}
}

// TestATrialThatTakesRoomToSpare begins at once or not at all, so nobody is held up for it. What a job
// waits for is none to spare.
func TestATrialThatTakesRoomToSpare(t *testing.T) {
	play(t, 3, func(b *bench) {
		small, large := b.set(1, 1), b.set(2, 3)
		b.run()
		spares := func(size int64, want error) {
			t.Helper()
			began := time.Now()
			err := b.Probe(b.Context(), Trial{Profile: "java", Size: cores(size), Image: Image{"java", "sha256:1", "2.339.1"}, Lasts: time.Minute, Spare: true,
				Run: func(context.Context, Runner) error { return nil }})
			if !errors.Is(err, want) || time.Since(began) != 0 {
				t.Errorf("one of %d gave %v after %s", size, err, time.Since(began))
			}
		}
		b.queue(small, time.Hour)
		b.pass(time.Minute)
		spares(3, ErrNoRoom)
		spares(2, nil)
		b.pass(time.Minute)
		waits := b.queue(large, time.Minute)
		b.pass(time.Minute)
		spares(1, ErrNoRoom)
		b.pass(time.Hour)
		if waits.over.IsZero() {
			t.Errorf("the job that waited is %s", waits)
		}
	})
}

// TestTheTimeOfATrialBeginsWithIt, however long it waited for room.
func TestTheTimeOfATrialBeginsWithIt(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		b.queue(of, 30*time.Minute)
		b.pass(time.Minute)
		one := b.triesFor(b.Context(), 1, 5*time.Minute, 10*time.Minute, nil)
		b.pass(time.Hour)
		if one.err != nil || one.over.Sub(one.began) != 5*time.Minute {
			t.Errorf("it ran for %s and gave %v", one.over.Sub(one.began), one.err)
		}
	})
}

// TestWhatRunFoundIsTheAnswer though the trial is cut as it comes: a good one is good, and one that
// found something wrong says it beside why it was cut.
func TestWhatRunFoundIsTheAnswer(t *testing.T) {
	for _, found := range []error{nil, errors.New("the image has no program")} {
		play(t, 1, func(b *bench) {
			b.run()
			err := b.Probe(b.Context(), Trial{Profile: "java", Size: cores(1), Lasts: 2 * time.Minute, Run: func(ctx context.Context, _ Runner) error {
				<-ctx.Done()
				return found
			}})
			if !errors.Is(err, found) || found != nil && !strings.Contains(err.Error(), "did not end in 2m0s") {
				t.Errorf("of one that found %v the answer is %v", found, err)
			}
		})
	}
}

// TestATrialThatIsCut lets go of its room at once, whichever of the three ends it. It has the answer
// once its Run came back, and that one says why. Room was kept for one that waits.
func TestATrialThatIsCut(t *testing.T) {
	left := errors.New("nobody wants it any more")
	for name, tc := range map[string]struct {
		busy  bool // before it comes
		lasts time.Duration
		want  string
		began bool
	}{
		"its time is over":                 {false, 2 * time.Minute, "did not end in 2m0s", true},
		"whoever asked leaves":             {false, time.Hour, left.Error(), true},
		"whoever asked leaves as it waits": {true, time.Hour, "did not begin: " + left.Error(), false},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, 2, func(b *bench) {
				of := b.set(1, 1)
				b.run()
				if tc.busy {
					b.queue(of, 10*time.Minute)
					b.pass(time.Minute)
				}
				ctx, leave := context.WithCancelCause(b.Context())
				probe := b.triesFor(ctx, 2, 10*time.Hour, tc.lasts, nil)
				job := b.queue(of, time.Minute)
				b.pass(3 * time.Minute)
				leave(left)
				b.pass(time.Second)
				if probe.err == nil || !strings.Contains(probe.err.Error(), tc.want) || probe.answered.Before(probe.over) {
					t.Errorf("it ended at %s, and gave %v at %s", probe.over, probe.err, probe.answered)
				}
				b.pass(20 * time.Minute)
				if job.over.IsZero() || job.began.Sub(probe.answered) > boot+time.Second {
					t.Errorf("it was answered at %s, and the job is %s", probe.answered, job)
				}
				if probe.began.IsZero() == tc.began {
					t.Errorf("it began at %s", probe.began)
				}
				b.gone()
			})
		})
	}
}

// TestAStopCutsATrial and takes nothing away. Those that waited for room end too, and so does one
// that comes after it. The next controller removes what is left, and logs no trouble.
func TestAStopCutsATrial(t *testing.T) {
	play(t, 1, func(b *bench) {
		b.run()
		runs, waits, last := b.tries(b.Context(), 1, time.Hour), b.tries(b.Context(), 1, time.Hour), b.tries(b.Context(), 1, time.Hour)
		b.pass(time.Minute)
		b.stop()
		late := b.tries(b.Context(), 1, time.Hour)
		for _, one := range []*tried{runs, waits, last, late} {
			if !errors.Is(one.err, ErrStopped) {
				t.Errorf("one that began at %s gave %v", one.began, one.err)
			}
		}
		if all := b.open(); len(all) != 1 || all[0] != runs.runner || b.engine.container(runs.runner.Name) == nil {
			t.Errorf("the book has %+v, and the machine %d runners", all, len(b.engine.there))
		}
		b.start(1)
		b.pass(time.Second)
		b.gone()
		if again := b.tries(b.Context(), 1, time.Minute); again.began.IsZero() || b.logged() != "" {
			t.Errorf("the next probe began at %s, and the log has %s", again.began, b.logged())
		}
	})
}

// TestTheAnswerOfATrialWaitsForNoBook, whichever step that one refuses, nor for the machine to be
// free of it. Its room is free once the book has all of it, from this controller or from the next.
func TestTheAnswerOfATrialWaitsForNoBook(t *testing.T) {
	broken := errors.New("the image has no program")
	for _, step := range []string{"finished", "absent", "removed"} {
		for by, comes := range map[string]func(b *bench){"this controller": func(*bench) {}, "the next one": func(b *bench) { b.restart(1, time.Second) }} {
			t.Run(fmt.Sprintf("%s by %s", step, by), func(t *testing.T) {
				play(t, 1, func(b *bench) {
					of := b.set(1, 1)
					b.run()
					b.book.breaks(step, errDisk)
					probe := b.triesFor(b.Context(), 1, time.Minute, time.Hour, broken)
					b.pass(time.Minute)
					if !errors.Is(probe.err, broken) || probe.answered != probe.over {
						t.Errorf("it gave %v, %s after its end", probe.err, probe.answered.Sub(probe.over))
					}
					b.pass(tells + again)
					if n := len(b.engine.there); n != 0 {
						t.Errorf("the machine has %d runners", n)
					}
					comes(b)
					b.book.breaks(step, nil)
					b.pass(again)
					job := b.queue(of, time.Minute)
					b.pass(2 * time.Minute)
					if job.over.IsZero() {
						t.Errorf("the job is %s", job)
					}
					b.gone()
				})
			})
		}
	}
}
