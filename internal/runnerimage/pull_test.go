// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
)

// TestAWrongImageStopsNoOther, nor the passes that say that the controller lives: one that no
// registry has, one whose registry gives no answer, one whose pull hangs and one that does not serve.
func TestAWrongImageStopsNoOther(t *testing.T) {
	play(t, func(w *world) {
		w.publish("registry.test/hangs:1", "hangs")
		w.publish("registry.test/silent:1", "silent")
		w.publish("registry.test/unfit:1", "unfit")
		w.publish(node, "node")
		w.asking(func(ctx context.Context, call enginetest.Call, name string) error {
			if call == enginetest.Pull && strings.Contains(name, "hangs") || call == enginetest.Digest && strings.Contains(name, "silent") {
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		})
		w.checking(func(_ context.Context, image string) (string, error) {
			if image == "unfit" {
				return "", errNoDocker
			}
			return version, nil
		})
		w.serve(Profile{Name: "none", Image: "registry.test/none:1"}, Profile{Name: "hangs", Image: "registry.test/hangs:1"},
			Profile{Name: "silent", Image: "registry.test/silent:1"}, Profile{Name: "unfit", Image: "registry.test/unfit:1"},
			Profile{Name: "node", Image: node})
		w.gives("node", "node")
		w.wait(3 * time.Hour)
		w.has("hangs candidate image_missing", "unfit failed image_refused", "node current")
		for _, profile := range []string{"none", "silent"} {
			if why := w.keeper.Missing(profile); why.Code != "image_missing" || !strings.Contains(why.Message, "registry.test") {
				w.Errorf("%s has no image, and it says %+v", profile, why)
			}
		}
		if why := w.keeper.Missing("hangs"); !strings.Contains(why.Message, "2h0m0s") {
			w.Errorf("a pull that hangs says %+v", why)
		}
		if n := len(w.passed()); n < 3*60 {
			w.Errorf("there were %d passes in three hours", n)
		}
		for i, err := range w.passed() { // Two references have no row, and nothing else is said.
			var said []string
			if err != nil {
				said = strings.Split(err.Error(), "\n")
			}
			of := func(reference string) int { return strings.Count(strings.Join(said, "\n"), "did not give "+reference) }
			if none, silent := of("registry.test/none:1"), of("registry.test/silent:1"); none+silent != len(said) || i == 2*60 && none*silent != 1 {
				w.Fatalf("the pass %d says %v", i, err)
			}
		}
	})
}

func TestAnImageThatSomebodyPrunedComesAgain(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.first()
		w.asking(slow(enginetest.Pull, 5*time.Minute))
		w.prune(pinned)
		w.wait(time.Minute)
		w.gives("java", "")
		w.has("first current")
		w.wait(6 * time.Minute)
		w.gives("java", "first")
		w.checkedWere("first for java")
		// A registry that has it no more leaves it missing, and says so.
		mend := w.engine.Break(enginetest.Pull, enginetest.Always(errors.New("denied")))
		w.prune(pinned)
		w.wait(10 * time.Minute)
		w.has("first current image_missing")
		w.gives("java", "")
		if why := w.keeper.Missing("java"); why.Code != "image_missing" || !strings.Contains(why.Message, "denied") {
			w.Errorf("it says %+v", why)
		}
		mend()
		w.wait(20 * time.Minute)
		w.has("first current")
		w.gives("java", "first")
	})
}

// TestNothingIsPulledWhileTheDiskIsLow, a pull that goes on ends, and the image in force serves.
func TestNothingIsPulledWhileTheDiskIsLow(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(ofJava, Profile{Name: "node", Image: node})
		w.wait(time.Minute)
		w.lower(true)
		w.publish(java, "second")
		w.wait(2 * time.Hour)
		w.has("first current", "second candidate disk_low")
		w.gives("java", "first")
		w.publish(java, "third") // which the tag is asked for all the same
		w.wait(time.Hour + 3*time.Minute)
		w.has("first current", "third candidate disk_low")
		if n := w.engine.Calls(enginetest.Pull); n != 1 {
			w.Errorf("it pulled %d times", n)
		}
		w.lower(false)
		w.asking(slow(enginetest.Pull, 30*time.Minute))
		w.wait(time.Minute)
		w.has("first current", "third candidate")
		w.lower(true)
		w.wait(time.Minute)
		w.has("first current", "third candidate disk_low")
		w.machine("first")
		w.lower(false)
		w.wait(time.Hour + 3*time.Minute)
		w.has("first current", "third candidate") // It is pulled again.
		w.wait(30 * time.Minute)
		w.gives("java", "third")
		if n := w.logged("disk_low"); n != 3 { // of the second image, of the third, and of its pull
			w.Errorf("the disk was told %d times", n)
		}
	})
}

// TestADiskThatEachPullFills: one that is ended is begun again after waits that grow, up to a day,
// since it takes the same room each time. The tag is asked all the same, and what it has by then
// is what is pulled.
func TestADiskThatEachPullFills(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		var begun []time.Duration
		start := time.Now()
		w.asking(func(ctx context.Context, call enginetest.Call, _ string) error {
			if call != enginetest.Pull {
				return nil
			}
			begun = append(begun, time.Since(start).Truncate(time.Hour)) // each one takes some minutes until it is ended
			if err := after(ctx, 4*time.Minute); err != nil {
				return err
			}
			w.lower(true)
			<-ctx.Done()
			w.lower(false)
			return ctx.Err()
		})
		w.serve(ofJava)
		w.wait(75 * time.Hour)
		if want := []time.Duration{0, time.Hour, 3 * time.Hour, 7 * time.Hour, 15 * time.Hour, 31 * time.Hour, 55 * time.Hour}; !slices.Equal(begun, want) {
			w.Errorf("the pulls were begun after %v, want %v", begun, want)
		}
		w.has("first candidate disk_low")
		if why := w.keeper.Missing("java"); why.Code != "disk_low" || !strings.Contains(why.Message, "24h0m0s") {
			w.Errorf("between two pulls it says %+v", why)
		}
		w.asking(func(context.Context, enginetest.Call, string) error { return nil })
		w.publish(java, "second")
		w.wait(time.Hour + time.Minute)
		w.gives("java", "second")
	})
}

// TestAnImageForAnotherArchitecture is refused when that is what the registry gives.
func TestAnImageForAnotherArchitecture(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.engine.Publish(java, engine.Image{Architecture: "amd64"}, nil, nil)
		w.calls(pinned, "other")
		w.serve(ofJava)
		w.wait(3 * time.Hour)
		w.has("other failed image_refused")
		w.gives("java", "")
		if why := w.keeper.Missing("java"); why.Code != "image_refused" || !strings.Contains(why.Message, "amd64") {
			w.Errorf("it says %+v", why)
		}
		if n := w.engine.Calls(enginetest.Pull); n != 1 {
			w.Errorf("it pulled %d times", n)
		}
		w.checkedWere()
	})
}

// TestAnotherArchitectureInItsPlace: somebody pulled the digest of an index for another one, so
// what the machine has by that name serves nobody until the right one is there again.
func TestAnotherArchitectureInItsPlace(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.first()
		w.asking(slow(enginetest.Pull, 5*time.Minute))
		w.foreign.Store(pinned, true)
		w.wait(time.Minute)
		w.gives("java", "")
		image := Image{Reference: java, Digest: digestOf(pinned)}
		if found, err := w.keeper.Find(w.Context(), image); !errors.Is(err, engine.ErrNotFound) {
			w.Errorf("a runner found %+v, %v", found, err)
		}
		w.wait(6 * time.Minute)
		w.gives("java", "first")
		w.has("first current")
	})
}
