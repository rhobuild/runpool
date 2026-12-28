// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package iptables

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
)

// TestThePackHoldsEachSource: the licences of the program promise its sources, and how
// it is made from them, to whoever gets the image.
func TestThePackHoldsEachSource(t *testing.T) {
	sources := []Source{made("one", "the first"), made("two", "the second")}
	net := answers{sources[0].URL: "the first", sources[1].URL: "the second"}
	var packed bytes.Buffer
	if err := pack(t.Context(), &http.Client{Transport: net}, sources, &packed); err != nil {
		t.Fatal(err)
	}
	small, err := gzip.NewReader(&packed)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for all := tar.NewReader(small); ; {
		header, err := all.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(all)
		if err != nil {
			t.Fatal(err)
		}
		files[strings.TrimPrefix(header.Name, "runpool-sources/")] = string(content)
	}
	if files["archives/one-1.0.tar.gz"] != "the first" || files["archives/two-1.0.tar.gz"] != "the second" || files["recipe/build.go"] == "" {
		t.Errorf("the pack has %d files, and lacks a source or the recipe", len(files))
	}
	synctest.Test(t, func(t *testing.T) {
		delete(net, sources[1].URL)
		if err := pack(t.Context(), &http.Client{Transport: net}, sources, io.Discard); err == nil {
			t.Error("a pack that lacks a source is given")
		}
	})
}
