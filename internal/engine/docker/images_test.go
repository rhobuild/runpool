// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/types/registry"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

const (
	imageID = "sha256:" + sixtyFour
	pinned  = "registry.example/image@sha256:" + ours
)

// having is a Docker with one image, which is also in its registry.
func having(image map[string]any, asked func(*http.Request)) daemon {
	return func(r *http.Request) (int, any, error) {
		asked(r)
		switch _, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/"); {
		case path == "images/create":
			return http.StatusOK, map[string]any{"status": "Download complete"}, nil
		case strings.HasPrefix(path, "distribution/"):
			return http.StatusOK, map[string]any{"Descriptor": map[string]any{"digest": "sha256:" + ours}}, nil
		}
		return http.StatusOK, image, nil
	}
}

func unheard(*http.Request) {}

func TestACredentialGoesToItsRegistryAlone(t *testing.T) {
	login := func(of string) *engine.Login {
		return &engine.Login{Registry: of, User: secret.Hide("somebody"), Password: secret.Hide("a word")}
	}
	for name, c := range map[string]struct {
		image string
		login *engine.Login
		sent  registry.AuthConfig
		fails bool
	}{
		"of its registry":      {"registry.example/image", login("registry.example"), registry.AuthConfig{Username: "somebody", Password: "a word", ServerAddress: "registry.example"}, false},
		"of a port of it":      {"registry.example:5000/image", login("registry.example"), registry.AuthConfig{}, true},
		"of that port":         {"registry.example:5000/image", login("registry.example:5000"), registry.AuthConfig{Username: "somebody", Password: "a word", ServerAddress: "registry.example:5000"}, false},
		"of another registry":  {"registry.example/image", login("elsewhere.example"), registry.AuthConfig{}, true},
		"of Docker's registry": {"image", login("docker.io"), registry.AuthConfig{Username: "somebody", Password: "a word", ServerAddress: "docker.io"}, false},
		"of no registry":       {"image", login(""), registry.AuthConfig{}, true},
		"with none":            {"registry.example/image", nil, registry.AuthConfig{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			var sent []registry.AuthConfig
			e := engineOf(t, having(map[string]any{"Architecture": "arm64"}, func(r *http.Request) {
				if r.Method == http.MethodGet && !strings.Contains(r.URL.Path, "/distribution/") {
					return // it reads what the machine has
				}
				with, err := authconfig.Decode(r.Header.Get(registry.AuthHeader))
				if err != nil {
					t.Error(err)
				}
				sent = append(sent, *with)
			}))
			_, pull := e.Pull(t.Context(), c.image+"@sha256:"+ours, "arm64", c.login)
			_, digest := e.Digest(t.Context(), c.image+":1", c.login)
			if (pull != nil) != c.fails || (digest != nil) != c.fails {
				t.Errorf("Pull gave %v and Digest %v; want an error: %v", pull, digest, c.fails)
			}
			want := []registry.AuthConfig{c.sent, c.sent}
			if c.fails {
				want = nil
			}
			if !slices.Equal(sent, want) {
				t.Errorf("Docker was given %+v; want %+v", sent, want)
			}
		})
	}
}

// TestADigestIsAskedOfOneTag, and of the newest image by a name with none.
func TestADigestIsAskedOfOneTag(t *testing.T) {
	for name, want := range map[string]string{
		"registry.example/image:1": "registry.example/image:1",
		"registry.example/image":   "registry.example/image:latest",
		"image:1":                  "docker.io/library/image:1",
	} {
		var asked string
		e := engineOf(t, having(nil, func(r *http.Request) { asked = r.URL.Path }))
		if got, err := e.Digest(t.Context(), name, nil); err != nil || got != "sha256:"+ours {
			t.Errorf("%s has the digest %q, %v", name, got, err)
		}
		if path := "/v1.57/distribution/" + want + "/json"; asked != path {
			t.Errorf("%s: Docker was asked %s; want %s", name, asked, path)
		}
	}
}

// TestAPullIsOfOneImage: the bytes that were named, for one architecture. The name
// with its digest is no tag, though the store of containerd has it among them.
func TestAPullIsOfOneImage(t *testing.T) {
	var asked url.Values
	e := engineOf(t, having(map[string]any{"Id": imageID, "Architecture": "arm64", "RepoTags": []string{pinned}}, func(r *http.Request) {
		if r.Method == http.MethodPost {
			asked = r.URL.Query()
		}
	}))
	got, err := e.Pull(t.Context(), "registry.example/image:1@sha256:"+ours, "arm64", nil)
	if err != nil || got.ID != imageID || got.Digest != "sha256:"+ours || len(got.Names) > 0 {
		t.Errorf("got %+v, %v", got, err)
	}
	want := url.Values{"fromImage": {"registry.example/image"}, "tag": {"sha256:" + ours}, "platform": {"linux/arm64"}}
	if !maps.EqualFunc(asked, want, slices.Equal) {
		t.Errorf("Docker was asked for %v; want %v", asked, want)
	}
	asked = nil
	for _, name := range []string{"registry.example/image:1", "registry.example/image", "No Name", ""} {
		if got, err := e.Pull(t.Context(), name, "arm64", nil); err == nil || asked != nil {
			t.Errorf("%q gave %+v, %v, and Docker was asked for %v", name, got, err, asked)
		}
	}
	if got, err := e.Digest(t.Context(), "No Name", nil); err == nil {
		t.Errorf("what is no name has the digest %q", got)
	}
}

func TestAnImageOfAnotherMachineIsRefused(t *testing.T) {
	e := engineOf(t, having(map[string]any{"Id": imageID, "Architecture": "amd64"}, unheard))
	if got, err := e.Pull(t.Context(), pinned, "arm64", nil); !errors.Is(err, engine.ErrOtherArchitecture) {
		t.Errorf("a machine of arm64 was given %+v, %v", got, err)
	}
}

// TestAPullIsTriedAgainForWhatPasses, and an answer that stays is told at once.
func TestAPullIsTriedAgainForWhatPasses(t *testing.T) {
	inTheNews := func() (int, any, error) {
		return http.StatusOK, map[string]any{"errorDetail": map[string]any{"message": "connection reset by peer"}}, nil
	}
	for name, c := range map[string]struct {
		answer func() (int, any, error)
		fails  int // how many times it is given
		tries  int
		took   time.Duration
		absent bool
	}{
		"the registry is away for a moment":  {func() (int, any, error) { return said(http.StatusServiceUnavailable, "try later") }, 2, 3, 4 * time.Second, false},
		"the registry stays away":            {func() (int, any, error) { return said(http.StatusServiceUnavailable, "try later") }, 9, 3, 4 * time.Second, false},
		"the network fails in the middle":    {inTheNews, 1, 2, 2 * time.Second, false},
		"the credential is refused":          {func() (int, any, error) { return said(http.StatusUnauthorized, "who is it") }, 9, 1, 0, false},
		"the credential opens another image": {func() (int, any, error) { return said(http.StatusForbidden, "denied") }, 9, 1, 0, false},
		"the registry was asked too often":   {func() (int, any, error) { return said(http.StatusTooManyRequests, "slow down") }, 9, 1, 0, false},
		"Docker cannot do it":                {func() (int, any, error) { return said(http.StatusNotImplemented, "unsupported") }, 9, 1, 0, false},
		"nobody published it":                {func() (int, any, error) { return said(http.StatusNotFound, "manifest unknown") }, 9, 1, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tries, whole := 0, having(map[string]any{"Id": imageID, "Architecture": "arm64"}, unheard)
				e := engineOf(t, func(r *http.Request) (int, any, error) {
					if r.Method == http.MethodPost {
						if tries++; tries <= c.fails {
							return c.answer()
						}
					}
					return whole(r)
				})
				start := time.Now()
				got, err := e.Pull(t.Context(), pinned, "arm64", nil)
				if took := time.Since(start); tries != c.tries || took != c.took {
					t.Errorf("%d tries in %s; want %d in %s", tries, took, c.tries, c.took)
				}
				if c.fails < c.tries {
					if err != nil || got.ID != imageID {
						t.Errorf("got %+v, %v", got, err)
					}
					return
				}
				if err == nil || errors.Is(err, engine.ErrNotFound) != c.absent || errors.Is(err, engine.ErrUnavailable) {
					t.Errorf("got %+v, %v; want an error that says that it is not there: %v", got, err, c.absent)
				}
			})
		})
	}
}

// TestAPullIsLeftInItsPause when its context ends there.
func TestAPullIsLeftInItsPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tries := 0
		e := engineOf(t, func(*http.Request) (int, any, error) {
			tries++
			return said(http.StatusServiceUnavailable, "try later")
		})
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		start := time.Now()
		_, err := e.Pull(ctx, pinned, "arm64", nil)
		if took := time.Since(start); !errors.Is(err, context.DeadlineExceeded) || tries != 1 || took != time.Second {
			t.Errorf("got %v after %d tries in %s; want the error of its context after one, in a second", err, tries, took)
		}
	})
}

func TestAnImageIsReadWhole(t *testing.T) {
	e := engineOf(t, having(map[string]any{
		"Id": imageID, "RepoTags": []string{"image:1"}, "RepoDigests": []string{"image@sha256:" + ours}, "Architecture": "arm64", "Size": 42,
		"Config": map[string]any{"User": "1001:1001", "WorkingDir": "/home/runner", "Env": []string{"A=b"}, "Labels": map[string]string{"c": "d"}},
	}, unheard))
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
		"by its tag":                    {"registry.example/image:1", "1.57", map[string]any{"RepoDigests": two}, "sha256:" + ours},
		"by its digest":                 {pinned, "1.57", map[string]any{"RepoDigests": two}, "sha256:" + ours},
		"by its ID":                     {imageID, "1.57", map[string]any{"RepoDigests": two}, "sha256:" + another},
		"by a name that was given here": {"mine:1", "1.57", map[string]any{"RepoDigests": two}, "sha256:" + another},
		"loaded":                        {"mine:1", "1.57", map[string]any{}, ""},
		"loaded in containerd":          {"mine:1", "1.57", map[string]any{"Descriptor": contained, "RepoDigests": two[1:]}, ""},
		"built in containerd":           {"mine:1", "1.57", map[string]any{"Descriptor": contained, "RepoDigests": two[1:], "Identity": map[string]any{"Build": []map[string]any{{"Ref": "a"}}}}, ""},
		"pulled in containerd":          {pinned, "1.57", map[string]any{"Descriptor": contained, "RepoDigests": two[1:], "Identity": pulled}, "sha256:" + ours},
		"whose tag has another image":   {imageID, "1.57", map[string]any{"Descriptor": contained, "Identity": pulled}, "sha256:" + ours},
		"when the API first says it":    {"mine:1", "1.53", map[string]any{"Descriptor": contained, "RepoDigests": two[1:]}, ""},
		"before the API says it":        {pinned, "1.52", map[string]any{"Descriptor": contained, "RepoDigests": two[1:]}, "sha256:" + ours},
	} {
		t.Run(name, func(t *testing.T) {
			e := &Engine{cli: speaking(t, having(c.image, unheard), c.version)}
			if got, err := e.Image(t.Context(), c.asked); err != nil || got.Digest != c.want {
				t.Errorf("got %q, %v; want %q", got.Digest, err, c.want)
			}
		})
	}
}

// TestEachImageIsListed, but for one that goes away while they are read.
func TestEachImageIsListed(t *testing.T) {
	e := engineOf(t, func(r *http.Request) (int, any, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/images/json"):
			return http.StatusOK, []map[string]any{{"Id": "sha256:" + ours}, {"Id": "sha256:" + another}, {"Id": imageID}}, nil
		case strings.Contains(r.URL.Path, another):
			return said(http.StatusNotFound, "no such image")
		case strings.Contains(r.URL.Path, ours):
			return http.StatusOK, map[string]any{"Id": "sha256:" + ours, "Architecture": "arm64"}, nil
		}
		return http.StatusOK, map[string]any{"Id": imageID, "Architecture": "amd64"}, nil
	})
	all, err := e.Images(t.Context())
	if err != nil || len(all) != 2 || all[0].ID != "sha256:"+ours || all[0].Architecture != "arm64" || all[1].ID != imageID {
		t.Errorf("got %+v, %v", all, err)
	}
	silent := engineOf(t, func(r *http.Request) (int, any, error) {
		if strings.HasSuffix(r.URL.Path, "/images/json") {
			return http.StatusOK, []map[string]any{{"Id": imageID}}, nil
		}
		return said(http.StatusInternalServerError, "it cannot be read")
	})
	if all, err := silent.Images(t.Context()); err == nil {
		t.Errorf("an image that cannot be read gave the list %+v", all)
	}
}

// TestAnImageInUseStays: nothing is forced, and what Docker calls a conflict is not
// taken for a name that somebody has.
func TestAnImageInUseStays(t *testing.T) {
	var asked url.Values
	status := http.StatusConflict
	e := engineOf(t, func(r *http.Request) (int, any, error) {
		if asked = r.URL.Query(); r.Method != http.MethodDelete || !strings.HasSuffix(r.URL.Path, "/images/"+imageID) {
			t.Errorf("it asked %s %s", r.Method, r.URL)
		}
		if status == http.StatusOK {
			return status, []map[string]any{{"Deleted": imageID}}, nil
		}
		return said(status, "it is used by a stopped container")
	})
	remove := func(ctx context.Context) error { return e.RemoveImage(ctx, imageID) }
	if err := remove(t.Context()); err == nil || errors.Is(err, engine.ErrAlreadyExists) || asked.Has("force") {
		t.Errorf("it asked with %v and gave %v", asked, err)
	}
	status = http.StatusNotFound
	if err := remove(t.Context()); !errors.Is(err, engine.ErrNotFound) {
		t.Errorf("one that is not there gave %v", err)
	}
	status = http.StatusOK
	if err := remove(t.Context()); err != nil {
		t.Error(err)
	}
}
