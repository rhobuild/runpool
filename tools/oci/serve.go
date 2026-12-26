// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package oci

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/opencontainers/go-digest"
	spec "github.com/opencontainers/image-spec/specs-go/v1"
)

// Handler answers as the registry of this one image, for whoever pulls it by a
// digest, or by any tag, which is its index. With a user it asks for his name
// and password first. Docker speaks plain HTTP with an address of 127.0.0.1.
func (l *Layout) Handler(repository, user, password string) http.Handler {
	calls := http.NewServeMux()
	calls.HandleFunc("GET /v2/{$}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	calls.HandleFunc("GET /v2/"+repository+"/manifests/{reference}", func(w http.ResponseWriter, r *http.Request) {
		name := digest.Digest(r.PathValue("reference"))
		if !strings.Contains(name.String(), ":") { // a tag, which has none
			name = l.digest
		}
		l.give(w, r, name, true)
	})
	calls.HandleFunc("GET /v2/"+repository+"/blobs/{digest}", func(w http.ResponseWriter, r *http.Request) {
		l.give(w, r, digest.Digest(r.PathValue("digest")), false)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name, given, _ := r.BasicAuth(); user != "" && (name != user || given != password) {
			w.Header().Set("WWW-Authenticate", `Basic realm="registry"`)
			refuse(w, http.StatusUnauthorized, "UNAUTHORIZED", "a user and a password are needed")
			return
		}
		calls.ServeHTTP(w, r)
	})
}

// give answers with one blob, or with a part of it. The two kinds have an
// address each, and one is not found at that of the other.
func (l *Layout) give(w http.ResponseWriter, r *http.Request, name digest.Digest, manifest bool) {
	b, ok := l.blobs[name]
	if !ok || manifest != (b.kind == spec.MediaTypeImageIndex || b.kind == spec.MediaTypeImageManifest) {
		code := "BLOB_UNKNOWN"
		if manifest {
			code = "MANIFEST_UNKNOWN"
		}
		refuse(w, http.StatusNotFound, code, "it is not of this image")
		return
	}
	from, err := b.open()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer func() { _ = from.Close() }() // it was only read
	w.Header().Set("Content-Type", b.kind)
	w.Header().Set("Docker-Content-Digest", name.String())
	http.ServeContent(w, r, "", time.Time{}, from)
}

// refuse answers with an error in the form that the specification gives it.
func refuse(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	fmt.Fprintf(w, `{"errors":[{"code":%q,"message":%q}]}`, code, message)
}
