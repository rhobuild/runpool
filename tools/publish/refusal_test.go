// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"encoding/base64"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// What is not of this release stops it before anything is written, and the message says
// what is there.
func TestWhatIsNotOfThisReleaseStopsIt(t *testing.T) {
	const other = "9999999999999999999999999999999999999999"
	for _, test := range []struct {
		name string
		with func(*testing.T, *world, *built)
		says string
	}{
		{"no tag", func(_ *testing.T, w *world, _ *built) { w.kind = "" }, "the tag v2.0.0 is not there. Make it with git tag -s v2.0.0 " + commit},
		{"a tag with no object", func(_ *testing.T, w *world, _ *built) { w.kind = "commit" }, "is not annotated"},
		{"a tag that GitHub does not verify", func(_ *testing.T, w *world, _ *built) { w.annotate("v2.0.0", commit, false) }, `it says "unknown_key"`},
		{"a tag of another commit", func(_ *testing.T, w *world, _ *built) { w.annotate("v2.0.0", other, true) }, "is on the commit " + other + ", and this run is of the commit " + commit},
		{"a tag that was signed as another", func(_ *testing.T, w *world, _ *built) { w.annotate("v1.3.0", commit, true) }, "was signed as v1.3.0"},
		{"a changelog of another version", func(t *testing.T, _ *world, b *built) {
			b.write(t, "CHANGELOG.md", "# Changelog\n\n## Unreleased\n\nSoon.\n\n## 2.0.0\n\nText.\n")
		}, `its first heading is "## Unreleased", and the release is v2.0.0`},
		{"a version with no text", func(t *testing.T, _ *world, b *built) { b.write(t, "CHANGELOG.md", "## 2.0.0\n\n## v1.3.0\n\nText.\n") }, "has no text under it"},
		{"an image that is not the one that was proved", func(_ *testing.T, _ *world, b *built) { b.digest = "sha256:" + strings.Repeat("a", 64) }, "and the one that was proved is sha256:aaaa"},
		{"an image with other bytes", func(t *testing.T, _ *world, b *built) { b.pack(t, tampered(t, *b)) }, "failed to validate image"},
		{"the tag of the image on another image", func(t *testing.T, w *world, _ *built) {
			image, err := random.Index(16, 1, 1, random.WithSource(rand.NewSource(2)))
			if err != nil {
				t.Fatal(err)
			}
			r, err := registryOf(asked{repository: "rhobuild/runpool", actor: actor, credential: func() string { return token }}, w)
			if err != nil {
				t.Fatal(err)
			}
			if err := remote.WriteIndex(r.tag("v2.0.0"), image, r.with(t.Context())...); err != nil {
				t.Fatal(err)
			}
		}, "ghcr.io/rhobuild/runpool:2.0.0 is sha256:"},
		{"a draft with other bytes in a file", func(_ *testing.T, w *world, _ *built) {
			w.releases = []*held{{ID: 7, Author: author, words: words{Tag: "v2.0.0", Draft: true}, Assets: []*asset{{ID: 8, Name: "LICENSE", State: "uploaded", Digest: "sha256:b"}}}}
		}, "the draft of v2.0.0 has LICENSE as sha256:b, and here it is sha256:"},
		{"a draft with a file more", func(_ *testing.T, w *world, _ *built) {
			w.releases = []*held{{ID: 7, Author: author, words: words{Tag: "v2.0.0", Draft: true}, Assets: []*asset{{ID: 8, Name: "notes.txt", State: "uploaded", Digest: "sha256:b"}}}}
		}, "the draft of v2.0.0 has the file notes.txt, which is not of this release"},
		{"a release that lacks a file", func(_ *testing.T, w *world, _ *built) {
			w.releases = []*held{{ID: 7, Author: author, words: words{Tag: "v2.0.0"}}}
		}, "the release v2.0.0 has no whole LICENSE. It is published and does not change: take the next version"},
		{"a file whose name GitHub would change", func(t *testing.T, _ *world, b *built) { b.write(t, "files/a file", "x") }, "GitHub would change the name of"},
		{"a file whose dots GitHub would join", func(t *testing.T, _ *world, b *built) { b.write(t, "files/a..b", "x") }, "GitHub would change the name of"},
		{"no file", func(t *testing.T, _ *world, b *built) {
			if err := errors.Join(os.Rename(b.path("files"), b.path("other")), os.Mkdir(b.path("files"), 0o700)); err != nil {
				t.Fatal(err)
			}
		}, "is empty, and a release has files"},
	} {
		t.Run(test.name, func(t *testing.T) {
			w, b := newWorld(), build(t)
			test.with(t, w, &b)
			w.writes = nil
			m := start(t, w, b)
			if code := m.job(t.Context(), t); code != 1 || !strings.Contains(m.said.String(), test.says) {
				t.Errorf("it ended with %d and said\n%s", code, &m.said)
			}
			if len(w.writes) > 0 || len(w.attested) > 0 {
				t.Errorf("it wrote %q", w.writes)
			}
		})
	}
}

// tampered gives the layout of an image with one byte more in its largest part.
func tampered(t *testing.T, b built) string {
	t.Helper()
	folder := t.TempDir()
	if err := unpack(b.path("image.tar"), folder); err != nil {
		t.Fatal(err)
	}
	blobs, err := filepath.Glob(filepath.Join(folder, "blobs/sha256/*"))
	if err != nil {
		t.Fatal(err)
	}
	largest, size := "", int64(0)
	for _, name := range blobs {
		if state, err := os.Stat(name); err != nil {
			t.Fatal(err)
		} else if state.Size() > size {
			largest, size = name, state.Size()
		}
	}
	text, err := os.ReadFile(largest)
	if err != nil {
		t.Fatal(err)
	}
	text[len(text)/2] ^= 1
	if err := os.WriteFile(largest, text, 0o600); err != nil {
		t.Fatal(err)
	}
	return folder
}

// A release is published for good, so the second call does not take it for granted that
// the action ran, nor that what it attested is this release.
func TestNothingIsPublishedWithNoAttestation(t *testing.T) {
	b := build(t)
	for name, attest := range map[string]func(*testing.T, *world, string) error{
		"none":              func(*testing.T, *world, string) error { return nil },
		"of another commit": func(t *testing.T, w *world, list string) error { return w.attest(t.Context(), list, runs, "9999") },
		"of another workflow": func(t *testing.T, w *world, list string) error {
			return w.attest(t.Context(), list, strings.Replace(runs, "release", "ci", 1), commit)
		},
		"of the image alone": func(t *testing.T, w *world, list string) error {
			first, _, _ := strings.Cut(list, "\n")
			return w.attest(t.Context(), first, runs, commit)
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld()
				m := start(t, w, b)
				if code := m.call(t.Context(), "image"); code != 0 {
					t.Fatalf("the first call ended with %d:\n%s", code, &m.said)
				}
				list, err := os.ReadFile(filepath.Join(m.home, "subjects.txt"))
				if err == nil {
					err = attest(t, w, string(list))
				}
				if err != nil {
					t.Fatal(err)
				}
				if code := m.call(t.Context(), "release"); code != 1 || !strings.Contains(m.said.String(), "no attestation of this workflow names the image and every file") {
					t.Errorf("it ended with %d and said\n%s", code, &m.said)
				}
				if len(w.releases) > 0 {
					t.Errorf("there is a release: %+v", w.releases[0])
				}
			})
		})
	}
}

// The first call has every file attested. One that the folder has no more would be missing
// for good, so it stops both calls, and nothing attests the rest without it.
func TestAFileThatIsLostStopsIt(t *testing.T) {
	w, b := newWorld(), build(t)
	m := start(t, w, b)
	if code := m.call(t.Context(), "image"); code != 0 {
		t.Fatalf("the first call ended with %d:\n%s", code, &m.said)
	}
	list, err := os.ReadFile(filepath.Join(m.home, "subjects.txt"))
	if err = errors.Join(err, w.attest(t.Context(), string(list), runs, commit), os.Remove(b.path("files/LICENSE"))); err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"release", "image"} {
		m := start(t, w, b)
		if code := m.call(t.Context(), verb); code != 1 || !strings.Contains(m.said.String(), "names LICENSE too") {
			t.Errorf("%s ended with %d and said\n%s", verb, code, &m.said)
		}
	}
	if len(w.releases) > 0 {
		t.Errorf("there is a release: %+v", w.releases[0])
	}
}

// With no tag there GitHub would make one of its own, on the newest commit of main, and a
// release takes no file once it is published. So what goes away while the job runs stops it.
func TestNothingIsPublishedOnceAPartIsGone(t *testing.T) {
	b := build(t)
	for says, goes := range map[string]func(*world){
		"the release: the tag v2.0.0 is not there":                      func(w *world) { w.kind = "" },
		"the release: it failed 3 times, and it goes on from here when": func(w *world) { w.releases[0].Assets = w.releases[0].Assets[1:] },
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld()
			w.tagged = func() { goes(w) }
			m := start(t, w, b)
			if code := m.job(t.Context(), t); code != 1 || !strings.Contains(m.said.String(), says) {
				t.Errorf("it ended with %d and said\n%s", code, &m.said)
			}
			if len(w.releases) != 1 || !w.releases[0].Draft {
				t.Errorf("there is no draft: %+v", w.releases)
			}
		})
	}
}

// Whatever call is refused, and though the answer repeats all that it was given, no
// message and no file has the token in any of its forms.
func TestTheTokenNeverShows(t *testing.T) {
	t.Parallel()
	b := build(t)
	_, calls := whole(t, b)
	for fails := 1; fails <= calls; fails++ {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld()
			w.fails = fails
			m := start(t, w, b)
			m.job(t.Context(), t)
			m.call(t.Context(), "rehearse")
			text := m.said.String()
			left, err := filepath.Glob(filepath.Join(m.home, "*"))
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range left {
				more, err := os.ReadFile(name)
				if err != nil {
					t.Fatal(err)
				}
				text += string(more)
			}
			for _, form := range []string{token, base64.StdEncoding.EncodeToString([]byte(token)), base64.StdEncoding.EncodeToString([]byte(actor + ":" + token))} {
				if strings.Contains(text, form) {
					t.Errorf("with the call %d refused it shows the token:\n%s", fails, text)
				}
			}
		})
	}
}

// A service that takes a call and never answers ends the job with its name, and before
// the job is ended with nothing said.
func TestASilentServiceEndsTheJob(t *testing.T) {
	b := build(t)
	for host, says := range map[string]string{"api.github.com": "the tag of the version: it failed 3 times", "uploads.github.com": "the draft: it failed 3 times", "ghcr.io": "the image: it failed 3 times", "PUT ghcr.io": "the image: it failed 3 times"} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld()
			w.silent = host
			m := start(t, w, b)
			begun := time.Now()
			if code := m.job(t.Context(), t); code != 1 || !strings.Contains(m.said.String(), says) {
				t.Errorf("with a silent %s it ended with %d and said\n%s", host, code, &m.said)
			}
			if took := time.Since(begun); took > 40*time.Minute {
				t.Errorf("with a silent %s it took %s", host, took)
			}
		})
	}
}

// A rehearsal comes before the tag, and needs none. It fails for what would stop a release.
func TestARehearsalWritesNothing(t *testing.T) {
	b := build(t)
	w := newWorld()
	w.kind = ""
	m := start(t, w, b)
	if code := m.call(t.Context(), "rehearse"); code != 0 || strings.Count(m.said.String(), ": a release would ") != 6 || len(w.writes) > 0 {
		t.Errorf("before a release it ended with %d, wrote %q and said\n%s", code, w.writes, &m.said)
	}
	w.kind = "commit"
	if code := m.call(t.Context(), "rehearse"); code != 1 || !strings.Contains(m.said.String(), "is not annotated") {
		t.Errorf("with a tag that nobody signed it ended with %d and said\n%s", code, &m.said)
	}
}
