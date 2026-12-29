// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"

	registrytest "github.com/google/go-containerregistry/pkg/registry"
)

const (
	token  = "ghs_the-token-of-the-job"
	actor  = "maintainer"
	commit = "0f343b0931126a20f133d67c2b018a3b5e1c2d4e"
	runs   = "rhobuild/runpool/.github/workflows/release.yml@refs/heads/main"
)

// world is GitHub for one repository, with its registry, and no connection to either.
type world struct {
	mu       sync.Mutex
	registry http.Handler
	version  string // whose tag there is
	kind     string // of what that tag is; empty for no tag
	tag      string // the object of that tag, as GitHub gives it
	attested []string
	releases []*held
	last     int64
	writes   []string // each call that changed something, in order

	calls  int
	cut    int    // the call whose answer is lost, with every call after it
	stop   func() // ends the job that was cut
	fails  int    // the call that is refused with all that it was given
	lost   int    // the call that is heard and answered as if it was not
	silent string // the host that never answers, or a method and the host
	slow   int    // how many times a list of the releases does not have the newest one yet
	busy   int    // how many times GitHub cannot verify a signature yet
	tagged func() // happens once the image has its tag
}

// held is a release, with what this program wrote in it.
type held struct {
	ID     int64
	Author string
	Page   string
	Assets []*asset
	words
}

func newWorld() *world {
	w := &world{version: "v2.0.0", registry: registrytest.New(registrytest.Logger(log.New(io.Discard, "", 0)))}
	w.annotate(w.version, commit, true)
	return w
}

// annotate makes the tag of the version, signed as a name and on a commit.
func (w *world) annotate(name, on string, verified bool) {
	w.kind, w.tag = "tag", fmt.Sprintf(`{"tag":%q,"object":{"type":"commit","sha":%q},"verification":{"verified":%t,"reason":"unknown_key"}}`, name, on, verified)
}

var errLost = errors.New("the connection was lost")

// RoundTrip answers a call. One that is cut was heard, and nobody hears its answer.
func (w *world) RoundTrip(q *http.Request) (*http.Response, error) {
	if w.silent == q.URL.Host || w.silent == q.Method+" "+q.URL.Host { // the others go on meanwhile
		<-q.Context().Done()
		return nil, q.Context().Err()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cut > 0 && w.calls >= w.cut {
		return nil, errLost
	}
	w.calls++
	if q.Body == nil { // as a server has it
		q = q.Clone(q.Context())
		q.Body = http.NoBody
	}
	answer := httptest.NewRecorder()
	if w.calls == w.fails {
		refuse(answer, http.StatusForbidden, "no: "+fmt.Sprint(q.Header)+token)
		return answer.Result(), nil
	}
	w.serve(answer, q)
	if w.calls == w.cut {
		w.stop()
		return nil, errLost
	}
	if w.calls == w.lost {
		answer = httptest.NewRecorder()
		refuse(answer, http.StatusBadGateway, "the answer was lost")
	}
	result := answer.Result()
	result.Request = q
	return result, nil
}

func refuse(to http.ResponseWriter, status int, message string) {
	to.WriteHeader(status)
	give(to, map[string]string{"message": message})
}

func give(to io.Writer, answer any) {
	if err := json.NewEncoder(to).Encode(answer); err != nil {
		panic(err)
	}
}

func (w *world) serve(to http.ResponseWriter, q *http.Request) {
	if q.URL.Host == "ghcr.io" {
		w.serveImages(to, q)
		return
	}
	if q.Header.Get("Authorization") != "Bearer "+token {
		refuse(to, http.StatusUnauthorized, "Bad credentials")
		return
	}
	if q.Method != http.MethodGet {
		w.writes = append(w.writes, q.Method+" "+q.URL.Path)
	}
	path, ok := strings.CutPrefix(q.URL.Path, "/repos/rhobuild/runpool")
	var id int64
	switch {
	case !ok:
		refuse(to, http.StatusNotFound, "Not Found")
	case path == "/git/ref/tags/"+w.version && w.kind != "":
		fmt.Fprintf(to, `{"object":{"type":%q,"sha":"25a06e95"}}`, w.kind)
	case path == "/git/tags/25a06e95" && w.busy > 0:
		w.busy--
		fmt.Fprint(to, `{"verification":{"verified":false,"reason":"gpgverify_unavailable"}}`)
	case path == "/git/tags/25a06e95":
		fmt.Fprint(to, w.tag)
	case strings.HasPrefix(path, "/attestations/"):
		w.serveAttestations(to, strings.TrimPrefix(path, "/attestations/"))
	case path == "/releases" && q.Method == http.MethodGet:
		shown := []map[string]any{}
		for i, one := range w.releases {
			if w.slow > 0 && i == len(w.releases)-1 {
				w.slow--
				continue
			}
			shown = append(shown, one.shown())
		}
		var size, number int
		if _, err := fmt.Sscanf(q.URL.RawQuery, "per_page=%d&page=%d", &size, &number); err != nil {
			panic(err)
		}
		give(to, shown[min((number-1)*size, len(shown)):min(number*size, len(shown))])
	case path == "/releases":
		w.write(to, q, &held{Author: author})
	case scan(path, "/releases/assets/%d", &id):
		for _, one := range w.releases {
			one.Assets = slices.DeleteFunc(one.Assets, func(a *asset) bool { return a.ID == id && one.Draft })
		}
		to.WriteHeader(http.StatusNoContent)
	case scan(path, "/releases/%d/assets", &id):
		w.serveAssets(to, q, w.release(id))
	case scan(path, "/releases/%d", &id) && q.Method == http.MethodPatch:
		w.write(to, q, w.release(id))
	case scan(path, "/releases/%d", &id) && q.Method == http.MethodDelete:
		w.releases = slices.DeleteFunc(w.releases, func(one *held) bool { return one.ID == id })
		to.WriteHeader(http.StatusNoContent)
	default:
		refuse(to, http.StatusNotFound, "Not Found")
	}
}

func scan(path, format string, id *int64) bool {
	n, err := fmt.Sscanf(path, format, id)
	return n == 1 && err == nil && fmt.Sprintf(format, *id) == path
}

func (w *world) release(id int64) *held {
	for _, one := range w.releases {
		if one.ID == id {
			return one
		}
	}
	return &held{}
}

func (h *held) shown() map[string]any {
	return map[string]any{"id": h.ID, "tag_name": h.Tag, "draft": h.Draft, "html_url": h.Page, "author": map[string]string{"login": h.Author}}
}

// write makes a release or changes one. GitHub gives no job the right to name a commit
// whose workflows are others, and makes a tag when there is none.
func (w *world) write(to http.ResponseWriter, q *http.Request, one *held) {
	from := json.NewDecoder(q.Body)
	from.DisallowUnknownFields()
	if err := from.Decode(&one.words); err != nil || w.kind == "" && !one.Draft {
		refuse(to, http.StatusUnprocessableEntity, fmt.Sprint("Validation Failed ", err))
		return
	}
	if one.ID == 0 {
		w.last++
		one.ID = w.last
		w.releases = append(w.releases, one)
	}
	one.Page = "https://github.com/rhobuild/runpool/releases/tag/" + one.Tag
	give(to, one.shown())
}

func (w *world) serveAssets(to http.ResponseWriter, q *http.Request, of *held) {
	if q.Method == http.MethodGet {
		give(to, slices.Concat([]*asset{}, of.Assets))
		return
	}
	name := q.URL.Query().Get("name")
	text, err := io.ReadAll(q.Body)
	if err != nil || int64(len(text)) != q.ContentLength || q.URL.Host != "uploads.github.com" || !of.Draft ||
		slices.ContainsFunc(of.Assets, func(a *asset) bool { return a.Name == name }) {
		refuse(to, http.StatusUnprocessableEntity, "already_exists")
		return
	}
	w.last++
	of.Assets = append(of.Assets, &asset{ID: w.last, Name: name, State: "uploaded", Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(text))})
	to.WriteHeader(http.StatusCreated)
}

func (w *world) serveAttestations(to http.ResponseWriter, digest string) {
	type envelope struct {
		Payload []byte `json:"payload"`
	}
	found := []map[string]any{}
	for _, one := range w.attested {
		if strings.Contains(one, strings.TrimPrefix(digest, "sha256:")) {
			found = append(found, map[string]any{"bundle": map[string]any{"dsseEnvelope": envelope{[]byte(one)}}})
		}
	}
	if len(found) == 0 {
		refuse(to, http.StatusNotFound, "Not Found")
		return
	}
	give(to, map[string]any{"attestations": found})
}

// serveImages is the registry behind the exchange of the token that ghcr.io asks for.
func (w *world) serveImages(to http.ResponseWriter, q *http.Request) {
	given := base64.StdEncoding.EncodeToString([]byte(token))
	if q.URL.Path == "/token" {
		if _, password, _ := q.BasicAuth(); password != token {
			refuse(to, http.StatusForbidden, "denied")
			return
		}
		fmt.Fprintf(to, `{"token":%q}`, given)
		return
	}
	if q.Header.Get("Authorization") != "Bearer "+given {
		to.Header().Set("WWW-Authenticate", `Bearer realm="https://ghcr.io/token",service="ghcr.io",scope="repository:user/image:pull"`)
		refuse(to, http.StatusUnauthorized, "authentication required")
		return
	}
	if q.Method != http.MethodGet && q.Method != http.MethodHead {
		w.writes = append(w.writes, q.Method+" "+q.URL.Path)
	}
	if w.tagged != nil && strings.HasSuffix(q.URL.Path, "/manifests/2.0.0") && q.Method == http.MethodPut {
		w.tagged()
	}
	w.registry.ServeHTTP(to, q)
}

// attest is actions/attest: it signs one statement for a list in the form of shasum.
func (w *world) attest(ctx context.Context, list, by, on string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var names []string
	for line := range strings.Lines(list) {
		digest, name, _ := strings.Cut(strings.TrimSpace(line), "  ")
		names = append(names, fmt.Sprintf(`{"name":%q,"digest":{"sha256":%q}}`, name, digest))
	}
	repository, rest, _ := strings.Cut(by, "/.github/")
	path, ref, _ := strings.Cut(rest, "@")
	w.attested = append(w.attested, fmt.Sprintf(`{"_type":"https://in-toto.io/Statement/v1","subject":[%s],"predicateType":%q,"predicate":{"buildDefinition":{
		"externalParameters":{"workflow":{"ref":%q,"repository":"https://github.com/%s","path":".github/%s"}},"resolvedDependencies":[{"digest":{"gitCommit":%q}}]}}}`,
		strings.Join(names, ","), provenance, ref, repository, path, on))
	if w.calls++; w.calls == w.cut {
		w.stop()
		return errLost
	}
	return nil
}
