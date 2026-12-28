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
	for name, cannot := range map[string]string{"the way back": "first", "the next one": "third"} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				pinned := map[string]string{"first": w.publish(java, "first")}
				w.serve(Profile{Name: "java", Image: java})
				w.wait(time.Minute)
				pinned["second"] = w.publish(java, "second")
				w.wait(time.Hour)
				w.checking(func(ctx context.Context, _ string) (string, error) { return version, after(ctx, 30*time.Minute) })
				pinned["third"] = w.publish(java, "third")
				w.wait(time.Hour)
				w.has("first previous", "second current", "third candidate")
				w.asking(func(_ context.Context, call enginetest.Call, name string) error {
					if call == enginetest.Image && name == pinned[cannot] {
						return errors.New("500: the content of its configuration cannot be read")
					}
					return nil
				})
				w.restart(Profile{Name: "java", Image: java})
				w.wait(time.Minute)
				w.gives("java", "second")
				if r := w.row(cannot); r.Code != "image_missing" || !strings.Contains(r.Message, "configuration") {
					w.Errorf("its row says %+v", r.ErrorInfo)
				}
				if all := w.passed(); all[len(all)-1] == nil {
					w.Error("the pass does not tell of it")
				}
				w.publish(java, "fourth")
				w.wait(2 * time.Hour)
				w.gives("java", "fourth")
			})
		})
	}
}

// TestAnImageInForceThatTheEngineCannotRead serves on, since nothing says that it is gone. After a
// restart nothing says that it is here, and the one before serves.
func TestAnImageInForceThatTheEngineCannotRead(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		second := w.publish(java, "second")
		w.wait(time.Hour)
		w.asking(func(_ context.Context, call enginetest.Call, name string) error {
			if call == enginetest.Image && name == second {
				return errors.New("500: the content of its configuration cannot be read")
			}
			return nil
		})
		w.wait(time.Hour)
		w.gives("java", "second")
		w.has("first previous", "second current image_missing")
		if n := w.engine.Calls(enginetest.Pull); n != 2 {
			w.Errorf("it was pulled %d times", n)
		}
		w.restart(Profile{Name: "java", Image: java})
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
		tools, unfit := w.publish("registry.test/tools:1", "tools"), w.publish("registry.test/unfit:1", "unfit")
		w.checking(func(_ context.Context, image string) (string, error) {
			if image == "unfit" {
				return "", errNoDocker
			}
			return version, nil
		})
		w.serve(Profile{Name: "java", Image: java}, Profile{Name: "node", Image: node}, Profile{Name: "tools", Image: tools}, Profile{Name: "unfit", Image: unfit})
		w.wait(time.Minute)
		up := w.engine.Down(true)
		w.publish(java, "second")
		w.publish(node, "node")
		w.wait(time.Second)
		passes, asked := len(w.passed()), w.engine.Calls(enginetest.Image)
		w.wait(20 * time.Minute)
		w.gives("java", "first")
		w.has("first current", "tools current", "unfit failed image_refused")
		if why := w.keeper.Missing("unfit"); why.Code != "image_refused" {
			w.Errorf("one that was refused says %+v", why) // which is what is wrong with it, whatever the engine does
		}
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
		"the engine fails":            func(w *world, err error) func() { return w.engine.Break(enginetest.Image, enginetest.Always(err)) },
		"the store cannot be read":    func(w *world, err error) func() { return w.book.Break(statetest.Reads, statetest.Always(err)) },
		"the store cannot be written": func(w *world, err error) func() { return w.book.Break(statetest.Writes, statetest.Always(err)) },
	} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				w.publish(java, "java")
				pinned := w.publish(node, "node")
				mend := stops(w, errors.New("it broke"))
				w.checking(func(ctx context.Context, _ string) (string, error) { return version, after(ctx, time.Hour) })
				w.serve(Profile{Name: "java", Image: java}, Profile{Name: "node", Image: pinned})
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

// TestATroubleOfTheMachineThatComesBackIsToldAgain, and once each time.
func TestATroubleOfTheMachineThatComesBackIsToldAgain(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		for range 2 {
			mend := w.book.Break(statetest.Reads, statetest.Always(errors.New("the store is away")))
			w.wait(5 * time.Minute)
			mend()
			w.wait(5 * time.Minute)
		}
		if n := w.logged("the store is away"); n != 2 {
			w.Errorf("it was told %d times", n)
		}
	})
}

// TestAStateThatMovedToAnotherMachine says of no image that it passed there. What that machine has
// by the same digest is checked, and nothing serves until then.
func TestAStateThatMovedToAnotherMachine(t *testing.T) {
	play(t, func(w *world) {
		here := state.Engine{ID: "one", Name: "docker", Architecture: arch}
		w.publish(java, "first")
		w.change(func(tx *state.Tx) error { return tx.RecordEngine(here) })
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.gives("java", "first")
		w.stop()
		here.ID = "two"
		w.change(func(tx *state.Tx) error { return tx.RecordEngine(here) })
		w.checking(func(ctx context.Context, _ string) (string, error) { return version, after(ctx, time.Hour) })
		w.serve(Profile{Name: "java", Image: java})
		w.wait(59 * time.Minute)
		w.gives("java", "")
		w.has("first candidate")
		w.wait(2 * time.Minute)
		w.gives("java", "first")
		w.checkedWere("first for java", "first for java")
	})
}
