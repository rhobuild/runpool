// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

var errNoDocker = fmt.Errorf("%w: it has no dockerd", ErrUnfit)

// TestACheckIsGivenItsImage by the names of its row, with what the machine has.
func TestACheckIsGivenItsImage(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Second)
		if want := []Image{{Reference: java, Digest: digestOf(pinned)}}; !slices.Equal(w.given, want) {
			w.Errorf("it was given %+v, want %+v", w.given, want)
		}
	})
}

// TestAnImageThatDoesNotServeIsLeftForADay, and the one in force serves on.
func TestAnImageThatDoesNotServeIsLeftForADay(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.checking(func(context.Context, string) (string, error) { return "", errNoDocker })
		w.wait(time.Hour)
		w.has("first current", "second failed image_refused")
		if r := w.row("second"); !strings.Contains(r.Message, "dockerd") {
			w.Errorf("the row says %q", r.Message)
		}
		w.wait(23*time.Hour + 58*time.Minute)
		w.checkedWere("first for java", "second for java")
		w.wait(2 * time.Minute)
		w.checkedWere("first for java", "second for java", "second for java")
		w.gives("java", "first")
		if n := w.logged("image_refused"); n != 1 {
			w.Errorf("it was told %d times", n)
		}
		// The next digest of the tag takes the place of the one that failed.
		w.checking(func(context.Context, string) (string, error) { return version, nil })
		w.publish(java, "third")
		w.wait(time.Hour)
		w.gives("java", "third")
	})
}

// TestAnImageThatFailedAndIsGone is brought again when its day went by, and checked.
func TestAnImageThatFailedAndIsGone(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "first")
		w.checking(func(context.Context, string) (string, error) { return "", errNoDocker })
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.prune(pinned)
		w.checking(func(context.Context, string) (string, error) { return version, nil })
		w.wait(day - 2*time.Minute)
		w.has("first failed image_refused")
		w.machine()
		w.wait(2 * time.Minute)
		w.gives("java", "first")
	})
}

// TestADayIsADayWhateverTheClockSays: the row has a moment of a clock that was put back since.
func TestADayIsADayWhateverTheClockSays(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.wait(time.Hour)
		w.fails("second", 3)
		w.wait(time.Minute)
		w.stop()
		w.book.put = 1000 * time.Hour
		w.serve(Profile{Name: "java", Image: java})
		w.wait(24*time.Hour + time.Minute)
		w.gives("java", "second")
	})
}

// TestAProfileThatWasCorrected has its image at the next start: what was refused may have been its
// variables or its files. One that is refused again is left for a day.
func TestAProfileThatWasCorrected(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.checking(func(context.Context, string) (string, error) { return "", errNoDocker })
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.restart(Profile{Name: "java", Image: java})
		w.wait(23 * time.Hour)
		w.has("first failed image_refused")
		w.checkedWere("first for java", "first for java")
		w.checking(func(context.Context, string) (string, error) { return version, nil })
		w.restart(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.gives("java", "first")
	})
}

// TestACheckThatFailsForTheMachine says nothing of the image, which is checked again. Each one
// takes the room of a job, so they come less often as they go on failing.
func TestACheckThatFailsForTheMachine(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.checking(func(context.Context, string) (string, error) { return "", errors.New("no network could be made") })
		w.serve(Profile{Name: "java", Image: java})
		w.wait(6 * time.Hour)
		w.has("first candidate image_unchecked")
		w.gives("java", "")
		if why := w.keeper.Missing("java"); why.Code != "image_unchecked" || !strings.Contains(why.Message, "no network") {
			w.Errorf("it says %+v", why)
		}
		w.mu.Lock()
		n := len(w.checks)
		w.mu.Unlock()
		if n < 6 || n > 12 {
			w.Errorf("it was checked %d times in six hours", n)
		}
		if n := w.logged("image_unchecked"); n != 1 {
			w.Errorf("it was told %d times", n)
		}
		w.checking(func(context.Context, string) (string, error) { return version, nil })
		w.wait(time.Hour)
		w.has("first current")
	})
}

// TestAReasonThatIsAnotherEachTime is logged some times, and the row has the last one.
func TestAReasonThatIsAnotherEachTime(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		var n atomic.Int64
		w.checking(func(context.Context, string) (string, error) {
			return "", fmt.Errorf("no network with the number %d", n.Add(1))
		})
		w.serve(Profile{Name: "java", Image: java})
		w.wait(20 * time.Hour)
		if r := w.row("first"); n.Load() < 20 || !strings.HasSuffix(r.Message, fmt.Sprintf("number %d", n.Load())) {
			w.Errorf("after %d checks the row says %q", n.Load(), r.Message)
		}
		if n := w.logged("image_unchecked"); n != 10 {
			w.Errorf("it was told %d times", n)
		}
	})
}

// TestATroubleOfAnImageThatPassedSince is told again when it comes back.
func TestATroubleOfAnImageThatPassedSince(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		noNetwork := func(context.Context, string) (string, error) { return "", errors.New("no network could be made") }
		w.checking(noNetwork)
		w.wait(time.Hour)
		w.checking(func(context.Context, string) (string, error) { return version, nil })
		w.wait(time.Hour)
		w.gives("java", "second")
		w.fails("second", 3)
		w.checking(noNetwork)
		w.wait(day + time.Hour)
		w.has("first current", "second failed start_failing")
		if n := w.logged("no network could be made"); n != 2 {
			w.Errorf("it was told %d times", n)
		}
	})
}

// TestACheckIsLeftWithItsImage when the tag has another one: it takes the room of a job for nothing,
// and what it says is told by nobody.
func TestACheckIsLeftWithItsImage(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.checking(func(context.Context, string) (string, error) { return "", errNoDocker })
		w.wait(time.Hour)
		w.stop()
		w.book.put = -day // a day went by, so it is tried again
		var ended atomic.Bool
		w.checking(func(ctx context.Context, image string) (string, error) {
			if image == "third" {
				return version, nil
			}
			<-ctx.Done()
			ended.Store(true)
			return "", errors.New("the machine is stopped")
		})
		w.serve(Profile{Name: "java", Image: java})
		w.wait(30 * time.Minute)
		w.checkedWere("first for java", "second for java", "second for java")
		w.publish(java, "third")
		w.wait(33 * time.Minute)
		w.gives("java", "third")
		w.machine("first", "third")
		if !ended.Load() || w.logged("image_unchecked") > 0 {
			w.Errorf("the check ended: %t, and it says\n%s", ended.Load(), w.log.String())
		}
	})
}

// TestACheckThatNeverEnds is left after a day, and holds up nothing else of its reference.
func TestACheckThatNeverEnds(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.checking(func(ctx context.Context, _ string) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		})
		w.serve(Profile{Name: "java", Image: java})
		w.wait(24*time.Hour - time.Second)
		w.has("first candidate")
		w.checking(func(context.Context, string) (string, error) { return version, nil })
		w.wait(2 * time.Second)
		w.has("first candidate image_unchecked")
		if why := w.keeper.Missing("java"); !strings.Contains(why.Message, "24h0m0s") {
			w.Errorf("it says %+v", why)
		}
		w.wait(time.Minute)
		w.gives("java", "first")
	})
}

// TestARunnerSaysOneVersion: one digest has the same runner always, and says which one it is.
func TestARunnerSaysOneVersion(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.wait(time.Hour)
		w.fails("second", 3)
		w.wait(time.Minute)
		w.stop()
		w.book.put = -day // a day went by
		w.checking(func(context.Context, string) (string, error) { return "9.9.9", nil })
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Second)
		w.has("first current", "second failed image_refused")
		if r := w.row("second"); !strings.Contains(r.Message, "9.9.9") || !strings.Contains(r.Message, version) {
			w.Errorf("the row says %q", r.Message)
		}
		w.publish(java, "third")
		w.checking(func(context.Context, string) (string, error) { return "", nil })
		w.wait(time.Hour + 3*time.Minute)
		w.has("first current", "third failed image_refused")
	})
}

// TestACheckWhoseAnswerWasLost: the book has the image in force and gave an error. What the checks
// before said of it is said no more.
func TestACheckWhoseAnswerWasLost(t *testing.T) {
	for name, wrong := range map[string]error{"after one that failed for the machine": errors.New("no network could be made"), "after a refusal": errNoDocker} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				w.publish(java, "first")
				w.checking(func(context.Context, string) (string, error) { return "", wrong })
				w.serve(Profile{Name: "java", Image: java})
				w.wait(time.Second)
				w.checking(func(context.Context, string) (string, error) { return version, nil })
				came := w.loses("first", Current)
				w.wait(day + time.Minute)
				if !came() {
					w.Error("no answer was lost")
				}
				w.gives("java", "first")
				w.has("first current")
				w.checkedWere("first for java", "first for java")
			})
		})
	}
}

// TestALowDiskEndsNoCheck: only a pull takes more of it.
func TestALowDiskEndsNoCheck(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.checking(func(ctx context.Context, _ string) (string, error) { return version, after(ctx, time.Hour) })
		w.serve(Profile{Name: "java", Image: java})
		w.wait(10 * time.Minute)
		w.lower(true)
		w.wait(51 * time.Minute)
		w.gives("java", "first")
		w.checkedWere("first for java")
	})
}

// TestAStoreThatRefusesToWrite keeps no image from serving, and what a check said is written down
// when it takes it, with no other check.
func TestAStoreThatRefusesToWrite(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.checking(func(ctx context.Context, _ string) (string, error) { return version, after(ctx, time.Hour) })
		w.wait(time.Hour + 30*time.Minute)
		full := errors.New("the disk is full")
		mend := w.book.Break(statetest.Writes, statetest.Always(full))
		w.wait(time.Hour)
		w.gives("java", "first")
		w.has("first current", "second candidate")
		if last := w.passed(); !errors.Is(last[len(last)-1], full) {
			w.Errorf("the last pass gave %v", last[len(last)-1])
		}
		if n := w.logged("the disk is full"); n != 1 {
			w.Errorf("it was told %d times", n)
		}
		w.prune(pinned)
		w.wait(time.Minute)
		w.gives("java", "first") // it was brought again meanwhile
		mend()
		w.wait(time.Minute)
		w.gives("java", "second")
		w.checkedWere("first for java", "second for java")
	})
}

// TestAStoreThatCannotBeRead leaves what serves as it was.
func TestAStoreThatCannotBeRead(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.book.Break(statetest.Reads, statetest.Never())
		w.wait(time.Hour)
		w.gives("java", "first")
		if all := w.passed(); len(all) < 60 || all[len(all)-1] == nil {
			w.Errorf("there were %d passes, and the last one gave %v", len(all), all[len(all)-1])
		}
	})
}
