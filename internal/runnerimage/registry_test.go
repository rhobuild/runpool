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

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestWhatFailedIsTriedAgainSoon, and then after waits that grow: 30 seconds, one minute, two, five,
// ten, and then an hour each time.
func TestWhatFailedIsTriedAgainSoon(t *testing.T) {
	for _, call := range []enginetest.Call{enginetest.Digest, enginetest.Pull} {
		t.Run(string(call), func(t *testing.T) {
			play(t, func(w *world) {
				pinned := w.publish(java, "java")
				mend := w.engine.Break(call, enginetest.Always(errors.New("denied")))
				w.serve(ofJava)
				w.wait(3*time.Minute + 31*time.Second)
				if n := w.engine.Calls(call); n != 4 {
					w.Errorf("it was asked %d times", n)
				}
				w.wait(24 * time.Hour)
				if n := w.engine.Calls(call); n < 27 || n > 30 {
					w.Errorf("it was asked %d times in a day", n)
				}
				mend()
				w.wait(time.Hour)
				w.gives("java", "java")
				// Once it went well, the first wait is a short one again.
				w.engine.Break(call, enginetest.Always(errors.New("503 from the registry")))
				w.prune(pinned)
				before := w.engine.Calls(call)
				w.wait(2 * time.Hour)
				if n := w.engine.Calls(call) - before; n < 6 {
					w.Errorf("then it was asked %d times in two hours", n)
				}
			})
		})
	}
}

// TestARegistryThatWasAskedTooOften is left alone for an hour, for each image of it that is not
// here, and only that one.
func TestARegistryThatWasAskedTooOften(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "java")
		w.publish(node, "node")
		w.publish("registry.test/tools:1", "tools")
		pinned := w.publish("registry.test/pinned:1", "pinned")
		var limited atomic.Bool
		limited.Store(true)
		w.asking(func(_ context.Context, call enginetest.Call, name string) error {
			if limited.Load() && call == enginetest.Digest && name == java {
				return fmt.Errorf("%w: 429 Too Many Requests", engine.ErrLimited)
			}
			if limited.Load() && call != enginetest.Image {
				return after(w.Context(), time.Second) // so each one is asked for what is left after the refusal
			}
			return nil
		})
		w.serve(ofJava, Profile{Name: "node", Image: node},
			Profile{Name: "tools", Image: "registry.test/tools:1"}, Profile{Name: "pinned", Image: "registry.test/pinned@" + digestOf(pinned)})
		w.wait(59 * time.Minute)
		w.gives("node", "node")
		w.gives("java", "")
		for _, profile := range []string{"java", "tools"} {
			if why := w.keeper.Missing(profile); why.Code != "image_missing" || !strings.Contains(why.Message, "too often") {
				w.Errorf("%s says %+v", profile, why)
			}
		}
		if n := w.engine.Calls(enginetest.Digest); n != 2 { // of the two tags that were asked for at once
			w.Errorf("the registries answered %d times", n)
		}
		limited.Store(false)
		w.wait(2 * time.Minute)
		for _, called := range []string{"java", "tools", "pinned"} {
			w.gives(called, called)
		}
	})
}

// TestALoginGoesToItsRegistryAlone, and neither its user nor its password is written anywhere.
func TestALoginGoesToItsRegistryAlone(t *testing.T) {
	play(t, func(w *world) {
		w.parts.Heard = func(credential string, err error) error {
			if err != nil {
				err = fmt.Errorf("by %s: %w", credential, err)
			}
			return err
		}
		login := &engine.Login{Registry: "registry.test", User: secret.Hide("user-of-images"), Password: secret.Hide("password-of-images")}
		w.publish(java, "java", login)
		w.publish(node, "node")
		w.publish("registry.test/secret:1", "secret", &engine.Login{Registry: "registry.test", User: secret.Hide("another"), Password: secret.Hide("one")})
		w.publish("tools", "tools", &engine.Login{Registry: "docker.io", User: secret.Hide("user-of-hub"), Password: secret.Hide("password-of-hub")})
		w.serve(Profile{Name: "java", Image: java, Credential: "images"}, Profile{Name: "node", Image: node},
			Profile{Name: "secret", Image: "registry.test/secret:1", Credential: "images"},
			Profile{Name: "the same", Image: "registry.test/secret:1", Credential: "others"}, Profile{Name: "tools", Image: "tools:latest", Credential: "hub"})
		w.wait(time.Minute)
		w.gives("java", "java")
		w.gives("node", "node")
		w.gives("tools", "tools")
		if why := w.keeper.Missing("secret"); why.Code != "image_missing" || !strings.Contains(why.Message, "registry.test") ||
			!strings.Contains(why.Message, "by images") || !strings.Contains(why.Message, "by others") {
			w.Errorf("two logins that are refused say %+v", why)
		}
		w.mu.Lock()
		logins := slices.Clone(w.logins)
		w.mu.Unlock()
		for _, asked := range logins {
			if asked != "images for registry.test" && asked != "others for registry.test" && asked != "hub for docker.io" {
				w.Errorf("the login %s was asked for", asked)
			}
		}
		if n := w.logged("user-of") + w.logged("password-of"); n > 0 || w.logged("registry.test/secret") == 0 {
			w.Errorf("the log has a login:\n%s", w.log.String())
		}
	})
}

// TestTheLoginThatServesIsFound among those of the profiles that name one image.
func TestTheLoginThatServesIsFound(t *testing.T) {
	play(t, func(w *world) {
		var heard []string
		w.parts.Heard = func(credential string, err error) error {
			w.mu.Lock()
			defer w.mu.Unlock()
			heard = append(heard, fmt.Sprintf("%s %t", credential, err == nil))
			return err
		}
		w.publish(java, "java", &engine.Login{Registry: "registry.test", User: secret.Hide("user-of-good"), Password: secret.Hide("password-of-good")})
		w.serve(Profile{Name: "one", Image: java}, Profile{Name: "two", Image: java, Credential: "bad"}, Profile{Name: "three", Image: java, Credential: "good"})
		w.wait(time.Minute)
		w.gives("one", "java")
		w.mu.Lock()
		defer w.mu.Unlock()
		if want := []string{"bad false", "good true", "bad false", "good true"}; !slices.Equal(heard, want) { // of the tag, and of the pull
			w.Errorf("the credentials heard %q, want %q", heard, want)
		}
	})
}

// TestARegistryThatFailsIsSaidOnce, by the row of an image that it has. A new one has none, so it is said
// of the pass when no other image says it.
func TestARegistryThatFailsIsSaidOnce(t *testing.T) {
	for image, says := range map[string]bool{"registry.test/new:1": false, node: true, "a.test/tools:1": false} {
		play(t, func(w *world) {
			w.publish(java, "java")
			w.publish("a.test/tools:1", "tools")
			w.checking(func(_ context.Context, image string) (string, error) {
				if image == "tools" { // So it has a row, and never serves.
					return "", errNoDocker
				}
				return version, nil
			})
			w.serve(Profile{Name: "java", Image: java}, Profile{Name: "tools", Image: "a.test/tools:1"})
			w.engine.Break(enginetest.Digest, enginetest.Always(errors.New("503 from the registry")))
			w.restart(Profile{Name: "java", Image: java}, Profile{Name: "new", Image: image})
			w.wait(5 * time.Minute)
			if r := w.row("java"); r.Code != "registry_failing" {
				w.Errorf("the image in force says %+v", r)
			}
			if all := w.passed(); (all[len(all)-1] != nil) != says {
				w.Errorf("beside a new image %s the last pass says %v", image, all[len(all)-1])
			}
		})
	}
}

// TestARegistryThatHasATagNoMore leaves the image in force where it is, and is told once with its code
// however often it says so. When that comes back it is told again, and the row has the last reason.
func TestARegistryThatHasATagNoMore(t *testing.T) {
	play(t, func(w *world) {
		w.first()
		mend := w.engine.Break(enginetest.Digest, enginetest.Always(engine.ErrNotFound))
		w.publish(java, "second")
		w.wait(3 * time.Hour)
		w.has("first current registry_failing")
		w.gives("java", "first")
		if n := w.logged("registry_failing"); n != 1 {
			w.Errorf("it was told %d times", n)
		}
		if n := w.engine.Calls(enginetest.Digest); n > 10 {
			w.Errorf("the registry was asked %d times in three hours", n)
		}
		mend()
		mend = w.engine.Break(enginetest.Pull, enginetest.Always(engine.ErrNotFound))
		w.wait(time.Hour)
		w.has("first current", "second candidate registry_failing")
		w.gives("java", "first")
		mend()
		w.wait(time.Hour)
		w.has("first previous", "second current")
		for _, reason := range []error{errors.New("503 from the registry"), engine.ErrNotFound} {
			w.engine.Break(enginetest.Digest, enginetest.Always(reason))
			w.wait(2 * time.Hour)
			if r := w.row("second"); !strings.Contains(r.Message, reason.Error()) {
				w.Errorf("the row says %q, and the last reason is %q", r.Message, reason)
			}
		}
		if n := w.logged("registry_failing"); n != 4 {
			w.Errorf("with the pull and the two that came later it was told %d times", n)
		}
	})
}
