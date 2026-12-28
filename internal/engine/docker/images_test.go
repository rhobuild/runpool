// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/types/registry"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// having is a Docker with one image, which is also in its registry.
func having(image map[string]any) daemon {
	return func(r *http.Request) (int, any, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/images/create"):
			return http.StatusOK, map[string]any{"status": "Download complete"}, nil
		case strings.Contains(r.URL.Path, "/distribution/"):
			return http.StatusOK, map[string]any{"Descriptor": map[string]any{"digest": "sha256:" + ours}}, nil
		}
		return http.StatusOK, image, nil
	}
}

func TestACredentialGoesToItsRegistryAlone(t *testing.T) {
	for name, c := range map[string]struct {
		image, registry string
		sent            bool
	}{
		"of its registry":      {"registry.example/image", "registry.example", true},
		"of a port of it":      {"registry.example:5000/image", "registry.example", false},
		"of another registry":  {"registry.example/image", "elsewhere.example", false},
		"of Docker's registry": {"image", "docker.io", true},
	} {
		login, sent := &engine.Login{Registry: c.registry, User: secret.Hide("somebody"), Password: secret.Hide("a word")}, 0
		e := engineOf(t, func(r *http.Request) (int, any, error) {
			with, err := authconfig.Decode(r.Header.Get(registry.AuthHeader))
			if err == nil && *with == (registry.AuthConfig{Username: "somebody", Password: "a word", ServerAddress: c.registry}) {
				sent++
			}
			return having(map[string]any{"Architecture": "arm64"})(r)
		})
		_, pull := e.Pull(t.Context(), c.image+"@sha256:"+ours, "arm64", login)
		_, digest := e.Digest(t.Context(), c.image+":1", login)
		if (pull == nil) != c.sent || (digest == nil) != c.sent || (sent == 2) != c.sent || (sent == 0) == c.sent {
			t.Errorf("%s: Pull gave %v and Digest %v, and it was sent %d times", name, pull, digest, sent)
		}
	}
}

// TestAnImageOfAnotherMachineIsRefused: Docker brings it, with no more than a warning.
func TestAnImageOfAnotherMachineIsRefused(t *testing.T) {
	if got, err := engineOf(t, having(map[string]any{"Architecture": "amd64"})).Pull(t.Context(), pinned, "arm64", nil); !errors.Is(err, engine.ErrOtherArchitecture) {
		t.Errorf("a machine of arm64 was given %+v, %v", got, err)
	}
}

// TestAPullIsTriedAgainForWhatPasses, and an answer that stays is told at once.
func TestAPullIsTriedAgainForWhatPasses(t *testing.T) {
	refused := func(status int) func() (int, any, error) {
		return func() (int, any, error) { return said(status, "it says no") }
	}
	for name, c := range map[string]struct {
		answer func() (int, any, error)
		fails  int // how many times it is given
		tries  int
		took   time.Duration
	}{
		"the registry is away for a moment": {refused(http.StatusServiceUnavailable), 2, 3, 4 * time.Second},
		"the registry stays away":           {refused(http.StatusServiceUnavailable), 9, 3, 4 * time.Second},
		"the network fails in the middle": {func() (int, any, error) {
			return http.StatusOK, map[string]any{"errorDetail": map[string]any{"message": "connection reset by peer"}}, nil
		}, 1, 2, 2 * time.Second},
		"the credential is refused":        {refused(http.StatusUnauthorized), 9, 1, 0},
		"the registry was asked too often": {refused(http.StatusTooManyRequests), 9, 1, 0},
		"nobody published it":              {refused(http.StatusNotFound), 9, 1, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tries, start := 0, time.Now()
				_, err := engineOf(t, func(r *http.Request) (int, any, error) {
					if r.Method == http.MethodPost {
						if tries++; tries <= c.fails {
							return c.answer()
						}
					}
					return having(map[string]any{"Architecture": "arm64"})(r)
				}).Pull(t.Context(), pinned, "arm64", nil)
				if took := time.Since(start); tries != c.tries || took != c.took || (err != nil) != (c.fails >= c.tries) {
					t.Errorf("%d tries in %s, and %v; want %d in %s", tries, took, err, c.tries, c.took)
				}
			})
		})
	}
}

// TestAnImageIsReadWhole. A name with its digest is no tag, though the store of containerd
// has it among them.
func TestAnImageIsReadWhole(t *testing.T) {
	e := engineOf(t, having(map[string]any{
		"Id": imageID, "RepoTags": []string{"image:1", pinned}, "RepoDigests": []string{"image@sha256:" + ours}, "Architecture": "arm64", "Size": 42,
		"Config": map[string]any{"User": "1001:1001", "WorkingDir": "/home/runner", "Env": []string{"A=b"}, "Labels": map[string]string{"c": "d"}},
	}))
	want := engine.Image{
		ID: imageID, Digest: "sha256:" + ours, Names: []string{"image:1"}, Architecture: "arm64", User: "1001:1001", Folder: "/home/runner",
		Variables: []string{"A=b"}, Labels: map[string]string{"c": "d"}, Size: 42,
	}
	if got, err := e.Image(t.Context(), "image:1"); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v, %v\nwant %+v", got, err, want)
	}
}

// TestTheDigestIsOfTheNameThatWasAsked, since one image may have come from two
// registries. What came from none has no digest, though containerd writes one.
func TestTheDigestIsOfTheNameThatWasAsked(t *testing.T) {
	two := []string{"localhost:5000/copy@sha256:" + another, "registry.example/image@sha256:" + ours}
	contained := map[string]any{"digest": "sha256:" + ours}
	pulled := map[string]any{"Pull": []map[string]any{{"Repository": "registry.example/image"}}}
	for name, c := range map[string]struct {
		asked, version string
		image          map[string]any
		want           string
	}{
		"by its tag":                  {"registry.example/image:1", "1.57", map[string]any{"RepoDigests": two}, "sha256:" + ours},
		"by its ID":                   {imageID, "1.57", map[string]any{"RepoDigests": two}, "sha256:" + another},
		"loaded":                      {"mine:1", "1.57", map[string]any{}, ""},
		"loaded in containerd":        {"mine:1", "1.57", map[string]any{"Descriptor": contained, "RepoDigests": two[1:]}, ""},
		"whose tag has another image": {imageID, "1.57", map[string]any{"Descriptor": contained, "Identity": pulled}, "sha256:" + ours},
		"before the API says it":      {pinned, "1.52", map[string]any{"Descriptor": contained, "RepoDigests": two[1:]}, "sha256:" + ours},
	} {
		e := &Engine{cli: speaking(t, having(c.image), c.version)}
		if got, err := e.Image(t.Context(), c.asked); err != nil || got.Digest != c.want {
			t.Errorf("%s: got %q, %v; want %q", name, got.Digest, err, c.want)
		}
	}
}

// TestAnErrorShowsNothingOfItsLogin, whether Docker refuses the call or tells the error in
// the news of a pull. It goes on saying the image, the rest of the text and its kind.
func TestAnErrorShowsNothingOfItsLogin(t *testing.T) {
	of := func(user, password string) *engine.Login {
		return &engine.Login{Registry: "registry.example", User: secret.Hide(user), Password: secret.Hide(password)}
	}
	marked := of("some body@example.com", "p&ss/w:rd+1%")
	for name, c := range map[string]struct {
		login      *engine.Login
		text, want string
	}{
		"as it was given":                     {marked, "some body@example.com with p&ss/w:rd+1% is refused", "[hidden] with [hidden] is refused"},
		"in a query":                          {marked, "?account=some+body%40example.com&password=p%26ss%2Fw%3Ard%2B1%25 timed out", "?account=[hidden]&password=[hidden] timed out"},
		"in a path":                           {marked, "/some%20body@example.com/p&ss%2Fw:rd+1%25/token", "/[hidden]/[hidden]/token"},
		"before a host":                       {marked, "https://some%20body%40example.com:p&ss%2Fw%3Ard+1%25@auth.example", "https://[hidden]:[hidden]@auth.example"},
		"whose password begins with the user": {of("some", "somebody"), "some with somebody", "[hidden] with [hidden]"},
		"with no user":                        {of("", "a word"), "one with a word", "one with [hidden]"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { // a pull is tried again after a pause
				_, digest := engineOf(t, func(*http.Request) (int, any, error) { return said(http.StatusTooManyRequests, c.text) }).
					Digest(t.Context(), "registry.example/image:1", c.login)
				_, pull := engineOf(t, func(*http.Request) (int, any, error) {
					return http.StatusOK, map[string]any{"errorDetail": map[string]any{"message": c.text}}, nil
				}).Pull(t.Context(), pinned, "arm64", c.login)
				for named, err := range map[string]error{"ask the registry for registry.example/image:1: ": digest, "pull " + pinned + ": ": pull} {
					if err == nil || !strings.HasPrefix(err.Error(), named) || !strings.HasSuffix(err.Error(), c.want) {
						t.Errorf("it says %v\nwant %s … %s", err, named, c.want)
					}
				}
				if !errors.Is(digest, engine.ErrLimited) {
					t.Errorf("%v is of no limit", digest)
				}
			})
		})
	}
}
