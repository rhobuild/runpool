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
				w.serve(Profile{Name: "java", Image: java})
				w.wait(3*time.Minute + 31*time.Second)
				if n := w.engine.Calls(call); n != 4 {
					w.Errorf("it was asked %d times", n)
				}
				w.wait(24 * time.Hour)
				if n := w.engine.Calls(call); n < 27 || n > 30 {
					w.Errorf("it was asked %d times in a day", n)
				}
				if n := w.logged("is being pulled"); n > 1 {
					w.Errorf("it is told %d times that it is pulled", n)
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
		w.serve(Profile{Name: "java", Image: java}, Profile{Name: "node", Image: node},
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

// TestEachRefusalIsToldAsItIsHeard, of each credential that was tried.
func TestEachRefusalIsToldAsItIsHeard(t *testing.T) {
	play(t, func(w *world) {
		w.parts.Heard = func(credential string, err error) error {
			if err == nil {
				return nil
			}
			return fmt.Errorf("by %s: %w; its file cannot be read", credential, err)
		}
		w.engine.Break(enginetest.Digest, enginetest.Always(errors.New("denied")))
		w.serve(Profile{Name: "one", Image: java, Credential: "a"}, Profile{Name: "two", Image: java, Credential: "b"})
		w.wait(time.Second)
		why := w.keeper.Missing("one").Message
		for _, want := range []string{"by a: denied", "by b: denied", "its file cannot be read"} {
			if !strings.Contains(why, want) {
				w.Errorf("it says %q, with no %q", why, want)
			}
		}
	})
}

// says is an engine whose registry gives one answer to each question.
type says struct {
	asked
	digest string
}

func (s says) Digest(context.Context, string, *engine.Login) (string, error) { return s.digest, nil }

// TestWhatIsNoDigestIsRefused, and nothing is looked for by it.
func TestWhatIsNoDigestIsRefused(t *testing.T) {
	play(t, func(w *world) {
		w.parts.Engine = says{asked{w}, "latest"}
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Hour)
		w.has()
		if why := w.keeper.Missing("java"); why.Code != "image_missing" || !strings.Contains(why.Message, "latest") {
			w.Errorf("it says %+v", why)
		}
	})
}

// TestTheRowHasTheLastReason, and the one in force alone says that its registry does not answer.
func TestTheRowHasTheLastReason(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.wait(time.Hour)
		for _, reason := range []string{"denied", "503 from the registry"} {
			w.engine.Break(enginetest.Digest, enginetest.Always(errors.New(reason)))
			w.wait(2 * time.Hour)
			w.has("first previous", "second current registry_failing")
			if r := w.row("second"); !strings.Contains(r.Message, reason) {
				w.Errorf("the row says %q, and the last reason is %q", r.Message, reason)
			}
		}
	})
}

// TestATroubleThatComesBackIsToldAgain, once it had ended.
func TestATroubleThatComesBackIsToldAgain(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		for range 2 {
			mend := w.engine.Break(enginetest.Digest, enginetest.Always(errors.New("denied")))
			w.wait(2 * time.Hour)
			mend()
			w.wait(2 * time.Hour)
		}
		if n := w.logged("registry_failing"); n != 2 {
			w.Errorf("it was told %d times", n)
		}
	})
}

// TestALoginGoesToItsRegistryAlone, and neither its user nor its password is written anywhere.
func TestALoginGoesToItsRegistryAlone(t *testing.T) {
	play(t, func(w *world) {
		login := &engine.Login{Registry: "registry.test", User: secret.Hide("user-of-images"), Password: secret.Hide("password-of-images")}
		w.publish(java, "java", login)
		w.publish(node, "node")
		w.publish("registry.test/secret:1", "secret", &engine.Login{Registry: "registry.test", User: secret.Hide("another"), Password: secret.Hide("one")})
		w.publish("tools", "tools", &engine.Login{Registry: "docker.io", User: secret.Hide("user-of-hub"), Password: secret.Hide("password-of-hub")})
		w.serve(Profile{Name: "java", Image: java, Credential: "images"}, Profile{Name: "node", Image: node},
			Profile{Name: "secret", Image: "registry.test/secret:1", Credential: "images"}, Profile{Name: "tools", Image: "tools:latest", Credential: "hub"})
		w.wait(time.Minute)
		w.gives("java", "java")
		w.gives("node", "node")
		w.gives("tools", "tools")
		if why := w.keeper.Missing("secret"); why.Code != "image_missing" || !strings.Contains(why.Message, "registry.test") {
			w.Errorf("a login that is refused says %+v", why)
		}
		w.mu.Lock()
		logins := slices.Clone(w.logins)
		w.mu.Unlock()
		for _, asked := range logins {
			if asked != "images for registry.test" && asked != "hub for docker.io" {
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

// TestEachRefusalOfARegistry leaves the image in force where it is, and is told once with its
// code however often it comes back.
func TestEachRefusalOfARegistry(t *testing.T) {
	for name, refusal := range map[string]error{
		"401": errors.New("401 Unauthorized"), "403": errors.New("403 Forbidden"),
		"404": fmt.Errorf("404: %w", engine.ErrNotFound), "429": fmt.Errorf("%w: 429 Too Many Requests", engine.ErrLimited), "a text alone": errors.New("toomanyrequests"),
		"nothing": context.DeadlineExceeded,
	} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				w.publish(java, "first")
				w.serve(Profile{Name: "java", Image: java})
				w.wait(time.Minute)
				mend := w.engine.Break(enginetest.Digest, enginetest.Always(refusal))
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
				mend = w.engine.Break(enginetest.Pull, enginetest.Always(refusal))
				w.wait(time.Hour)
				w.has("first current", "second candidate image_missing")
				w.gives("java", "first")
				if n := w.logged("image_missing"); n != 1 {
					w.Errorf("the pull was told %d times", n)
				}
				mend()
				w.wait(time.Hour)
				w.has("first previous", "second current")
			})
		})
	}
}
