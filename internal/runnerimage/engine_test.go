// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// TestAnImageThatTheEngineCannotRead holds up no other one of its reference: what is in force
// serves, also after a restart, and what the tag has next comes.
func TestAnImageThatTheEngineCannotRead(t *testing.T) {
	play(t, func(w *world) {
		w.first()
		w.checking(lasting(30 * time.Minute))
		second := w.publish(java, "second")
		w.wait(time.Hour)
		w.has("first current", "second candidate")
		w.asking(unread(second))
		w.restart(ofJava)
		w.wait(31 * time.Minute)
		w.gives("java", "first")
		if r := w.row("second"); r.Code != "image_unchecked" || !strings.Contains(r.Message, "configuration") {
			w.Errorf("its row says %+v", r.ErrorInfo)
		}
		if all := w.passed(); all[len(all)-1] != nil {
			w.Errorf("the pass tells of it too: %v", all[len(all)-1])
		}
		w.publish(java, "third")
		w.wait(2 * time.Hour)
		w.gives("java", "third")
	})
}

// TestANewImageThatTheEngineCannotRead has no row yet, so the pass tells of it.
func TestANewImageThatTheEngineCannotRead(t *testing.T) {
	play(t, func(w *world) {
		w.first()
		w.asking(unread(w.publish(java, "second")))
		w.wait(time.Hour)
		w.has("first current")
		if all := w.passed(); all[len(all)-1] == nil {
			w.Error("nothing tells of it")
		}
	})
}

// unread has the engine fail to tell of one image.
func unread(pinned string) func(context.Context, enginetest.Call, string) error {
	return func(_ context.Context, call enginetest.Call, name string) error {
		if call == enginetest.Image && name == pinned {
			return errors.New("500: the content of its configuration cannot be read")
		}
		return nil
	}
}

// TestAnImageInForceThatTheEngineCannotRead serves on, since nothing says that it is gone. After a
// restart nothing says that it is here, and the one before serves.
func TestAnImageInForceThatTheEngineCannotRead(t *testing.T) {
	play(t, func(w *world) {
		_, second := w.second()
		w.asking(unread(second))
		w.wait(time.Hour)
		w.gives("java", "second")
		w.has("first previous", "second current image_unchecked")
		if n := w.engine.Calls(enginetest.Pull); n != 2 {
			w.Errorf("it was pulled %d times", n)
		}
		w.restart(ofJava)
		w.gives("java", "first")
	})
}

// TestImagesThatTheEngineIsSlowToTellOf: they take the whole of a pass, and each other one has its
// turn in the next ones. The passes come all the same.
func TestImagesThatTheEngineIsSlowToTellOf(t *testing.T) {
	play(t, func(w *world) {
		w.publish(node, "node")
		w.asking(func(ctx context.Context, call enginetest.Call, name string) error {
			if call == enginetest.Image && strings.Contains(name, "stuck") {
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		})
		var profiles []Profile
		for n := range 10 {
			profiles = append(profiles, Profile{Name: fmt.Sprint(n), Image: fmt.Sprintf("registry.test/stuck@sha256:%064d", n)})
		}
		w.serve(append(profiles, Profile{Name: "node", Image: node})...)
		w.wait(15 * time.Minute)
		w.gives("node", "node")
		w.wait(45 * time.Minute)
		if n := len(w.passed()); n < 50 {
			w.Errorf("there were %d passes in an hour", n)
		}
	})
}

// TestTheEngineGoesAway: what serves stays what serves, and all goes on when it is back. It is asked
// once in each pass, since it would say the same of each image.
func TestTheEngineGoesAway(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		tools := w.publish("registry.test/tools:1", "tools")
		w.serve(ofJava, Profile{Name: "node", Image: node}, Profile{Name: "tools", Image: tools})
		w.wait(time.Minute)
		up := w.engine.Down(true)
		w.publish(java, "second")
		w.publish(node, "node")
		w.wait(time.Second)
		passes, asked := len(w.passed()), w.engine.Calls(enginetest.Image)
		w.wait(20 * time.Minute)
		w.gives("java", "first")
		w.has("first current", "tools current")
		all := w.passed()
		if !errors.Is(all[len(all)-1], engine.ErrUnavailable) {
			w.Errorf("the last pass gave %v", all[len(all)-1])
		}
		if n := w.engine.Calls(enginetest.Image) - asked; n > len(all)-passes {
			w.Errorf("%d passes asked it %d times", len(all)-passes, n)
		}
		up()
		w.wait(time.Hour)
		w.gives("java", "second")
		w.gives("node", "node")
	})
}

// TestAMachineThatAnswersNothingIsToldAsTheReason that a profile has no image, from the start, and
// is no reason any more once it answers.
func TestAMachineThatAnswersNothingIsToldAsTheReason(t *testing.T) {
	for name, stops := range map[string]func(w *world, err error) (mend func()){
		"the engine is away":          func(w *world, _ error) func() { return w.engine.Down(true) },
		"the store cannot be written": func(w *world, err error) func() { return w.book.Break(statetest.Writes, statetest.Always(err)) },
		"the store cannot be read":    func(w *world, err error) func() { return w.book.Break(statetest.Reads, statetest.Always(err)) },
	} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				w.publish(java, "java")
				pinned := w.publish(node, "node")
				mend := stops(w, errors.New("it broke"))
				w.checking(lasting(time.Hour))
				w.serve(ofJava, Profile{Name: "node", Image: pinned})
				w.wait(time.Minute)
				for _, profile := range []string{"java", "node"} {
					if why := w.keeper.Missing(profile); why.Code != "image_missing" || why.Message == "" {
						w.Errorf("%s says %+v", profile, why)
					}
				}
				mend()
				w.wait(31 * time.Second) // a pass that failed comes again soon, and so does a question
				w.has("java candidate", "node candidate")
				for _, profile := range []string{"java", "node"} {
					if why := w.keeper.Missing(profile); why.Code != "" {
						w.Errorf("while it is checked %s says %+v", profile, why)
					}
				}
			})
		})
	}
}

// TestAStateThatMovedToAnotherMachine says of no image that it passed there. What that machine has
// by the same digest is checked, and nothing serves until then.
func TestAStateThatMovedToAnotherMachine(t *testing.T) {
	play(t, func(w *world) {
		here := state.Engine{ID: "one", Name: "docker", Architecture: arch}
		w.publish(java, "first")
		w.change(func(tx *state.Tx) error { return tx.RecordEngine(here) })
		w.serve(ofJava)
		w.wait(time.Minute)
		w.gives("java", "first")
		w.stop()
		here.ID = "two"
		w.change(func(tx *state.Tx) error { return tx.RecordEngine(here) })
		w.checking(lasting(time.Hour))
		w.serve(ofJava)
		w.wait(59 * time.Minute)
		w.gives("java", "")
		w.has("first candidate")
		w.wait(2 * time.Minute)
		w.gives("java", "first")
		w.checkedWere("first for java", "first for java")
	})
}

// TestWhatTheEngineDidNotSayIsOverOnceItDoes, also while the check of the image waits for its room.
func TestWhatTheEngineDidNotSayIsOverOnceItDoes(t *testing.T) {
	play(t, func(w *world) {
		w.first()
		mend := w.engine.Break(enginetest.Image, enginetest.Always(errors.New("500 from the engine")))
		w.checking(lasting(5 * time.Hour))
		w.restart(ofJava)
		w.wait(time.Minute)
		w.has("first current image_unchecked")
		mend()
		w.wait(time.Minute)
		w.has("first current")
	})
}
