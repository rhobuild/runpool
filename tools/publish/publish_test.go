// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/validate"
)

// built is what the jobs before this one hand over.
type built struct {
	version, folder, digest string
	image                   v1.ImageIndex
}

func (b built) path(name string) string { return filepath.Join(b.folder, name) }

// build makes an image for two architectures, the files of a release and a changelog.
func build(t *testing.T) built {
	t.Helper()
	image, err := random.Index(512, 2, 2, random.WithSource(rand.NewSource(1)))
	if err != nil {
		t.Fatal(err)
	}
	digest, err := image.Digest()
	if err != nil {
		t.Fatal(err)
	}
	b := built{"v2.0.0", t.TempDir(), digest.String(), image}
	unpacked, err := layout.Write(t.TempDir(), empty.Index)
	if err == nil {
		err = unpacked.AppendIndex(image)
	}
	if err != nil {
		t.Fatal(err)
	}
	b.pack(t, string(unpacked))
	b.write(t, "files/compose.yaml", "image: ghcr.io/rhobuild/runpool@"+b.digest+"\n")
	b.write(t, "files/release.json", `{"version":"v2.0.0"}`)
	b.write(t, "files/LICENSE", "a licence\n")
	b.write(t, "CHANGELOG.md", "# Changelog\n\n## 2.0.0\n\nOne image. Read [the runbook](docs/runbook.md#upgrade).\n\n### Fixes\n\n- One.\n\n## v1.3.0 — 2026-09-02\n\nBefore.\n")
	return b
}

func (b built) pack(t *testing.T, folder string) {
	t.Helper()
	to, err := os.Create(b.path("image.tar"))
	if err != nil {
		t.Fatal(err)
	}
	all := tar.NewWriter(to)
	for _, err := range []error{all.AddFS(os.DirFS(folder)), all.Close(), to.Close()} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func (b built) write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(b.path(name)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.path(name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// machine is a new one of GitHub, for one start of the job.
type machine struct {
	world *world
	built built
	home  string
	said  strings.Builder
}

func (m *machine) call(ctx context.Context, verb string) int {
	set := map[string]string{
		"GITHUB_REPOSITORY": "rhobuild/runpool", "GITHUB_SHA": commit, "GITHUB_WORKFLOW_REF": runs, "GITHUB_ACTOR": actor,
		"GITHUB_TOKEN": token, "GITHUB_OUTPUT": filepath.Join(m.home, "output"), "RUNNER_TEMP": m.home,
	}
	return run(ctx, []string{verb, "-version", m.built.version, "-digest", m.built.digest, "-layout", m.built.path("image.tar"),
		"-files", m.built.path("files"), "-changelog", m.built.path("CHANGELOG.md")},
		func(name string) string { return set[name] }, m.world, &m.said, &m.said)
}

// job is what the workflow does: this program, GitHub's action and this program.
func (m *machine) job(ctx context.Context, t *testing.T) int {
	t.Helper()
	if code := m.call(ctx, "image"); code != 0 {
		return code
	}
	output, err := os.ReadFile(filepath.Join(m.home, "output"))
	if err != nil {
		t.Fatal(err)
	}
	if list := strings.TrimSpace(strings.TrimPrefix(string(output), "subjects=")); list != "" {
		text, err := os.ReadFile(list)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.world.attest(ctx, string(text), runs, commit); err != nil {
			return 1
		}
	}
	return m.call(ctx, "release")
}

func start(t *testing.T, w *world, b built) *machine {
	return &machine{world: w, built: b, home: t.TempDir()}
}

// published says all that a person finds: the releases with their files, the image that
// he pulls by its tag, whole, and what is attested.
func (w *world) published(t *testing.T) string {
	t.Helper()
	var text strings.Builder
	for _, one := range w.releases {
		fmt.Fprintf(&text, "%+v by %s\n", one.words, one.Author)
		for _, a := range one.Assets {
			fmt.Fprintf(&text, "  %s %s %s\n", a.Name, a.State, a.Digest)
		}
	}
	fmt.Fprintf(&text, "%d attestations\n", len(w.attested))
	w.cut, w.lost = 0, 0
	r, err := registryOf(asked{repository: "rhobuild/runpool", actor: actor, credential: func() string { return token }}, w)
	if err != nil {
		t.Fatal(err)
	}
	image, err := remote.Index(r.tag("v2.0.0"), r.with(t.Context())...)
	if err != nil {
		return text.String() + err.Error()
	}
	digest, wrong := image.Digest()
	tags, err := remote.List(r.name, r.with(t.Context())...)
	fmt.Fprintln(&text, digest, tags, errors.Join(wrong, err, validate.Index(image)))
	return text.String()
}

// whole makes a release with no cut, and gives what a person finds and how many calls
// it took.
func whole(t *testing.T, b built) (found string, calls int) {
	t.Helper()
	w := newWorld()
	m := start(t, w, b)
	if code := m.job(t.Context(), t); code != 0 {
		t.Fatalf("a release with no cut ended with %d:\n%s", code, &m.said)
	}
	if last := "\nv2.0.0 is at https://github.com/rhobuild/runpool/releases/tag/v2.0.0\n"; !strings.HasSuffix(m.said.String(), last) {
		t.Fatalf("it does not end with where the release is:\n%s", &m.said)
	}
	calls = w.calls
	found = w.published(t)
	for _, part := range []string{
		"Name:v2.0.0 Body:One image. Read [the runbook](https://github.com/rhobuild/runpool/blob/v2.0.0/docs/runbook.md#upgrade).\n\n### Fixes\n\n- One. Draft:false Prerelease:false Latest:legacy",
		"  LICENSE uploaded", "  compose.yaml uploaded", "  release.json uploaded", "1 attestations\n", b.digest + " [2.0.0] <nil>\n",
	} {
		if !strings.Contains(found, part) {
			t.Fatalf("the release lacks %q:\n%s", part, found)
		}
	}
	return found, calls
}

// A job may end after any call: the machine is lost, or its time. The second start is on
// a new machine, and what people find is the same as with no cut. The six steps have
// their ends among these calls.
func TestAReleaseThatWasCutEndsTheSame(t *testing.T) {
	t.Parallel()
	b := build(t)
	want, calls := whole(t, b)
	for cut := 1; cut <= calls; cut++ {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld()
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			w.cut, w.stop = cut, stop
			first := start(t, w, b)
			if code := first.job(ctx, t); code != 1 {
				t.Errorf("cut at call %d it ended with %d:\n%s", cut, code, &first.said)
			}
			w.cut = 0
			second := start(t, w, b)
			if code := second.job(t.Context(), t); code != 0 {
				t.Errorf("after a cut at call %d the second start ended with %d:\n%s", cut, code, &second.said)
			}
			if got := w.published(t); got != want {
				t.Errorf("after a cut at call %d people find\n%s\nand not\n%s", cut, got, want)
			}
		})
	}
}

// A call may be heard and answered as if it was not. One start is enough then, and
// makes one release: what was heard is found, and not sent again.
func TestAnAnswerThatIsLostWritesNothingTwice(t *testing.T) {
	t.Parallel()
	b := build(t)
	want, calls := whole(t, b)
	for lost := 1; lost <= calls; lost++ {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld()
			w.lost = lost
			m := start(t, w, b)
			if code := m.job(t.Context(), t); code != 0 {
				t.Errorf("with the answer %d lost it ended with %d:\n%s", lost, code, &m.said)
			}
			if got := w.published(t); got != want {
				t.Errorf("with the answer %d lost people find\n%s\nand not\n%s", lost, got, want)
			}
		})
	}
}

// A candidate is there for who asks for it by its name, and is never the latest release.
func TestACandidateIsNoFullRelease(t *testing.T) {
	w, b := newWorld(), build(t)
	b.version, w.version = "v2.0.0-rc.1", "v2.0.0-rc.1"
	w.annotate(b.version, commit, true)
	b.write(t, "CHANGELOG.md", "## 2.0.0-rc.1\n\nText.\n")
	m := start(t, w, b)
	if code := m.job(t.Context(), t); code != 0 {
		t.Fatalf("it ended with %d:\n%s", code, &m.said)
	}
	if got := w.releases[0].words; got.Draft || !got.Prerelease || got.Latest != "false" {
		t.Errorf("it is published as %+v", got)
	}
	if !slices.Contains(w.writes, "PUT /v2/rhobuild/runpool/manifests/2.0.0-rc.1") {
		t.Errorf("the image has no tag of its own: %q", w.writes)
	}
}

// GitHub may be unable to look at a signature for a while, which says nothing of the tag.
func TestASignatureIsVerifiedLate(t *testing.T) {
	b := build(t)
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		w.busy = 2
		m := start(t, w, b)
		if code := m.job(t.Context(), t); code != 0 {
			t.Errorf("it ended with %d:\n%s", code, &m.said)
		}
	})
}

// GitHub may take a draft and not have it in its list yet. There is one at the end.
func TestADraftThatIsShownLateIsOne(t *testing.T) {
	b := build(t)
	want, _ := whole(t, b)
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		w.slow = 3
		m := start(t, w, b)
		if code := m.job(t.Context(), t); code != 0 {
			t.Errorf("it ended with %d:\n%s", code, &m.said)
		}
		if got := w.published(t); got != want {
			t.Errorf("people find\n%s\nand not\n%s", got, want)
		}
	})
}

// What an earlier start may have left goes away by itself, also when the list of the
// releases has more than one page. The draft of a person stays.
func TestWhatACutUploadLeftIsReplaced(t *testing.T) {
	b := build(t)
	want, _ := whole(t, b)
	w := newWorld()
	draft := words{Tag: "v2.0.0", Draft: true}
	w.last = 9
	for i := range page {
		w.releases = append(w.releases, &held{Author: "a-person", words: words{Tag: fmt.Sprintf("v1.0.%d", i)}})
	}
	w.releases = append(w.releases,
		&held{ID: 5, Author: author, words: draft}, // the second of two, whose answer came late
		&held{ID: 4, Author: author, words: draft, Assets: []*asset{{ID: 6, Name: "LICENSE", State: "starter"}}},
		&held{ID: 3, Author: "a-person", words: draft})
	m := start(t, w, b)
	if code := m.job(t.Context(), t); code != 0 {
		t.Fatalf("it ended with %d:\n%s", code, &m.said)
	}
	w.releases = w.releases[page:]
	got := w.published(t)
	if mine := "{Tag:v2.0.0 Name: Body: Draft:true Prerelease:false Latest:} by a-person\n"; !strings.Contains(got, mine) || strings.Replace(got, mine, "", 1) != want {
		t.Errorf("people find\n%s", got)
	}
}

// A person may publish the draft of a job with what a cut upload left in it. It has every
// file, so it is done, and nothing makes another draft.
func TestWhatACutUploadLeftIsPublished(t *testing.T) {
	w, b := newWorld(), build(t)
	for range 2 {
		m := start(t, w, b)
		if code := m.job(t.Context(), t); code != 0 || len(w.releases) != 1 {
			t.Fatalf("it ended with %d and %d releases:\n%s", code, len(w.releases), &m.said)
		}
		w.releases[0].Assets = append(w.releases[0].Assets, &asset{ID: 99, Name: "LICENSE.1", State: "starter"})
	}
}
