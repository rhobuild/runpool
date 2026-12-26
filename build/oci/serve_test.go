// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package oci

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/opencontainers/go-digest"
	spec "github.com/opencontainers/image-spec/specs-go/v1"
)

const repository = "owner/name"

// ask makes one call to a registry, with no network.
func ask(registry http.Handler, method, path string, login ...string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	if len(login) == 2 {
		request.SetBasicAuth(login[0], login[1])
	}
	answer := httptest.NewRecorder()
	registry.ServeHTTP(answer, request)
	return answer
}

// TestAPullFindsEachBlob goes from a tag to the last layer, as Docker does.
func TestAPullFindsEachBlob(t *testing.T) {
	_, l := whole(t)
	public := l.Handler(repository, "", "")
	if got := ask(public, http.MethodGet, "/v2/"); got.Code != http.StatusOK {
		t.Errorf("the registry answers %d", got.Code)
	}
	bring := func(path string, name digest.Digest, into any) {
		t.Helper()
		head, whole := ask(public, http.MethodHead, path), ask(public, http.MethodGet, path)
		if digest.FromBytes(whole.Body.Bytes()) != name || whole.Header().Get("Docker-Content-Digest") != name.String() ||
			whole.Header().Get("Content-Type") != l.blobs[name].kind {
			t.Errorf("%s gives %d with %v, and %d bytes", path, whole.Code, whole.Header(), whole.Body.Len())
		}
		if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Length") != strconv.Itoa(whole.Body.Len()) {
			t.Errorf("the head of %s is %d with %v", path, head.Code, head.Header())
		}
		if into == nil {
			return
		}
		if err := json.Unmarshal(whole.Body.Bytes(), into); err != nil {
			t.Error(err)
		}
	}
	var of spec.Index
	bring("/v2/owner/name/manifests/2.0.0", l.digest, &of)
	bring("/v2/owner/name/manifests/"+l.Digest(), l.digest, nil)
	if len(of.Manifests) != 2 {
		t.Fatalf("the index is %+v", of)
	}
	for _, d := range of.Manifests {
		var one spec.Manifest
		bring("/v2/owner/name/manifests/"+d.Digest.String(), d.Digest, &one)
		for _, d := range append(one.Layers, one.Config) {
			bring("/v2/owner/name/blobs/"+d.Digest.String(), d.Digest, nil)
		}
	}
}

func TestWhatIsNotOfTheImageIsNotGiven(t *testing.T) {
	_, l := whole(t)
	image, err := l.Image("amd64")
	if err != nil {
		t.Fatal(err)
	}
	none := digest.FromBytes(nil).String()
	for _, test := range []struct {
		method, path, code string
		status             int
	}{
		{http.MethodGet, "/v2/owner/name/manifests/" + none, "MANIFEST_UNKNOWN", http.StatusNotFound},
		{http.MethodGet, "/v2/owner/name/manifests/" + none[:20], "MANIFEST_UNKNOWN", http.StatusNotFound},
		{http.MethodGet, "/v2/owner/name/manifests/" + digest.SHA512.FromBytes(nil).String(), "MANIFEST_UNKNOWN", http.StatusNotFound},
		{http.MethodGet, "/v2/owner/name/blobs/" + none, "BLOB_UNKNOWN", http.StatusNotFound},
		{http.MethodGet, "/v2/owner/name/blobs/" + image.Digest, "BLOB_UNKNOWN", http.StatusNotFound},
		{http.MethodGet, "/v2/owner/other/manifests/" + image.Digest, "", http.StatusNotFound},
		{http.MethodPost, "/v2/owner/name/blobs/uploads/", "", http.StatusNotFound},
		{http.MethodPut, "/v2/owner/name/manifests/2.0.0", "", http.StatusMethodNotAllowed},
	} {
		got := ask(l.Handler(repository, "", ""), test.method, test.path)
		if got.Code != test.status {
			t.Errorf("%s %s gives %d", test.method, test.path, got.Code)
		}
		if test.code == "" {
			continue
		}
		var says struct {
			Errors []struct{ Code, Message string }
		}
		if err := json.Unmarshal(got.Body.Bytes(), &says); err != nil || len(says.Errors) != 1 || says.Errors[0].Code != test.code {
			t.Errorf("%s says %s, %v", test.path, got.Body, err)
		}
	}
}

func TestAPullWithNoCredentialIsRefused(t *testing.T) {
	_, l := whole(t)
	private := l.Handler(repository, "somebody", "a word")
	for _, test := range []struct {
		name  string
		login []string
		want  int
	}{
		{"none", nil, http.StatusUnauthorized},
		{"another password", []string{"somebody", "another"}, http.StatusUnauthorized},
		{"another user", []string{"nobody", "a word"}, http.StatusUnauthorized},
		{"the right one", []string{"somebody", "a word"}, http.StatusOK},
	} {
		for _, path := range []string{"/v2/", "/v2/owner/name/manifests/" + l.Digest(), "/v2/owner/name/blobs/" + l.images[l.index.Manifests[0].Digest].Config.Digest.String()} {
			answer := ask(private, http.MethodGet, path, test.login...)
			if asks := answer.Header().Get("WWW-Authenticate") != ""; answer.Code != test.want || asks != (test.want == http.StatusUnauthorized) {
				t.Errorf("%s: %s gives %d with %v", test.name, path, answer.Code, answer.Header())
			}
		}
	}
}
