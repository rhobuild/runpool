// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

var (
	errNoDocker  = fmt.Errorf("%w: it has no dockerd", ErrUnfit)
	errNoNetwork = errors.New("no network could be made")
)

// TestAnImageThatDoesNotServeIsLeftForADay, and the one in force serves on.
func TestAnImageThatDoesNotServeIsLeftForADay(t *testing.T) {
	play(t, func(w *world) {
		w.first()
		w.publish(java, "second")
		w.checking(refusing(errNoDocker))
		w.wait(time.Hour)
		w.has("first current", "second failed image_refused")
		if r := w.row("second"); !strings.Contains(r.Message, "dockerd") {
			w.Errorf("the row says %q", r.Message)
		}
		w.wait(23*time.Hour + 58*time.Minute)
		w.checkedWere("first for java", "second for java")
		if n := w.logged("image_refused"); n != 1 {
			w.Errorf("it was told %d times", n)
		}
		w.checking(lasting(0))
		w.wait(2 * time.Minute)
		w.gives("java", "second")
		// Its starts fail now, so it is left for another day.
		w.fails("second", 3)
		w.wait(time.Hour)
		w.gives("java", "first")
		w.checkedWere("first for java", "second for java", "second for java")
		// The next digest of the tag takes the place of the one that failed.
		third := w.publish(java, "third")
		w.wait(time.Hour)
		w.gives("java", "third")
		// One that failed leaves, with what it says, when the tag goes back.
		w.checking(refusing(errNoDocker))
		w.publish(java, "fourth")
		w.wait(time.Hour)
		w.engine.Retag(java, third)
		w.wait(time.Hour + 5*time.Minute)
		w.has("first previous", "third current")
	})
}

// TestADayIsADayWhateverTheClockSays: the row has a moment of a clock that was put back since. An
// image that somebody removed meanwhile is brought again then.
func TestADayIsADayWhateverTheClockSays(t *testing.T) {
	play(t, func(w *world) {
		_, second := w.second()
		w.fails("second", 3)
		w.wait(time.Minute)
		w.stop()
		w.prune(second)
		w.book.put = 1000 * time.Hour
		w.serve(ofJava)
		w.wait(24*time.Hour + time.Minute)
		w.gives("java", "second")
	})
}

// TestAnImageThatWasRefusedIsCheckedAtEachStart, since the next controller may ask it for less. One that is
// refused again is left for a day.
func TestAnImageThatWasRefusedIsCheckedAtEachStart(t *testing.T) {
	play(t, func(w *world) {
		w.checking(refusing(errNoDocker))
		w.first()
		w.restart(ofJava)
		w.wait(23 * time.Hour)
		w.has("first failed image_refused")
		w.checkedWere("first for java", "first for java")
		w.checking(lasting(0))
		w.restart(ofJava)
		w.wait(time.Minute)
		w.gives("java", "first")
	})
}

// TestAProfileThatFitsNowhere is what is wrong with an image when it has no other one that could try it.
func TestAProfileThatFitsNowhere(t *testing.T) {
	for code, err := range map[string]error{"profile_invalid": ErrProfile, "image_unchecked": errors.New("no network could be made")} {
		play(t, func(w *world) {
			w.publish(java, "first")
			w.checkingAs(func(_ context.Context, profile, _ string) (string, error) {
				if profile == "big" {
					return "", ErrProfile
				}
				return "", err
			})
			w.serve(Profile{Name: "big", Image: java}, Profile{Name: "small", Image: java})
			w.wait(time.Minute)
			w.has("first candidate " + code)
		})
	}
}

// TestACheckThatFailsForTheMachine says nothing of the image, which is checked again. Each one
// takes the room of a job, so they come less often as they go on failing.
func TestACheckThatFailsForTheMachine(t *testing.T) {
	play(t, func(w *world) {
		w.checking(refusing(errNoNetwork))
		w.first()
		w.wait(6 * time.Hour)
		w.has("first candidate image_unchecked")
		w.gives("java", "")
		if why := w.keeper.Missing("java"); why.Code != "image_unchecked" || !strings.Contains(why.Message, "no network") {
			w.Errorf("it says %+v", why)
		}
		if n := w.checkedTimes("first for java"); n < 6 || n > 12 {
			w.Errorf("it was checked %d times in six hours", n)
		}
		if n := w.logged("no network could be made"); n != 1 {
			w.Errorf("it was told %d times", n)
		}
		w.checking(lasting(0))
		w.wait(time.Hour)
		w.has("first current")
	})
}

// TestACheckIsLeftWithItsImage when the tag has another one: it takes the room of a job for nothing,
// and what it says is told by nobody.
func TestACheckIsLeftWithItsImage(t *testing.T) {
	play(t, func(w *world) {
		w.first()
		w.publish(java, "second")
		w.checking(refusing(errNoDocker))
		w.wait(time.Hour)
		w.stop()
		w.book.put = -day // a day went by, so it is tried again
		var ended atomic.Bool
		w.checking(func(ctx context.Context, image string) (string, error) {
			if image != "second" {
				return version, nil
			}
			<-ctx.Done()
			ended.Store(true)
			return "", errors.New("the machine is stopped")
		})
		w.serve(ofJava)
		w.wait(30 * time.Minute)
		w.checkedWere("first for java", "second for java", "first for java", "second for java")
		w.publish(java, "third")
		w.wait(33 * time.Minute)
		w.gives("java", "third")
		w.machine("first", "third")
		if !ended.Load() || w.logged("image_unchecked") > 0 {
			w.Errorf("the check ended: %t, and it says\n%s", ended.Load(), w.log.String())
		}
	})
}

// TestACheckThatNeverEnds is left after a day. A disk that is low ends none, since only a pull takes more
// of it.
func TestACheckThatNeverEnds(t *testing.T) {
	play(t, func(w *world) {
		w.checking(lasting(1000 * time.Hour))
		w.publish(java, "first")
		w.serve(ofJava)
		w.lower(true)
		w.wait(24*time.Hour - time.Second)
		w.has("first candidate")
		w.checking(lasting(0))
		w.wait(2 * time.Second)
		w.has("first candidate image_unchecked")
		if why := w.keeper.Missing("java"); !strings.Contains(why.Message, "24h0m0s") {
			w.Errorf("it says %+v", why)
		}
		w.wait(time.Minute)
		w.gives("java", "first")
	})
}

// TestARunnerThatSaysNoVersion is of an image that does not serve, and one that fails is no trouble of
// this machine: no other try would say more.
func TestARunnerThatSaysNoVersion(t *testing.T) {
	play(t, func(w *world) {
		w.checking(func(context.Context, string) (string, error) { return "", nil })
		w.first()
		w.has("first failed image_refused")
	})
}

// TestAStoreThatRefusesToWrite keeps no image from serving, and what a check said is written down
// when it takes it, with no other check. An image that cannot leave for that is told, and stops no other.
func TestAStoreThatRefusesToWrite(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.first()
		w.publish(java, "second")
		w.checking(lasting(time.Hour))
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
		other := Profile{Name: "node", Image: node}
		w.publish(node, "node")
		w.checking(lasting(0))
		w.restart(ofJava, other)
		w.wait(time.Minute)
		w.book.Break(statetest.Writes, statetest.Always(full))
		w.stop()
		w.serve(other)
		w.wait(time.Minute)
		w.gives("node", "node")
		if last := w.passed(); !errors.Is(last[len(last)-1], full) {
			w.Errorf("with a profile less the last pass gave %v", last[len(last)-1])
		}
	})
}

// TestAStoreThatCannotBeRead leaves what serves as it was, and is told once each time.
func TestAStoreThatCannotBeRead(t *testing.T) {
	play(t, func(w *world) {
		w.first()
		for range 2 {
			mend := w.book.Break(statetest.Reads, statetest.Never())
			w.wait(time.Hour)
			w.gives("java", "first")
			if all := w.passed(); len(all) < 60 || all[len(all)-1] == nil {
				w.Errorf("there were %d passes, and the last one gave %v", len(all), all[len(all)-1])
			}
			mend()
			w.wait(2 * time.Minute)
		}
		if n := w.logged("the images cannot be kept"); n != 2 {
			w.Errorf("it was told %d times", n)
		}
	})
}
