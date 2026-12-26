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
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

// open gives the files of a pack.
func open(t *testing.T, pack []byte) map[string]string {
	t.Helper()
	small, err := gzip.NewReader(bytes.NewReader(pack))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for all := tar.NewReader(small); ; {
		header, err := all.Next()
		if errors.Is(err, io.EOF) {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(all)
		if err != nil {
			t.Fatal(err)
		}
		files[header.Name] = string(content)
	}
}

func TestThePackHoldsEachSource(t *testing.T) {
	sources := []Source{made("one", "the first"), made("two", "the second")}
	net := map[string][]byte{sources[0].URL: []byte("the first"), mirror + sources[1].Archive(): []byte("the second")}
	var first, second bytes.Buffer
	for _, to := range []*bytes.Buffer{&first, &second} {
		if err := pack(t.Context(), &http.Client{Transport: &answers{bodies: net}}, sources, to); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Error("two packs of the same sources differ")
	}
	if whole, err := gzip.NewReader(&second); err != nil {
		t.Fatal(err)
	} else if all, err := io.ReadAll(whole); err != nil || !bytes.HasSuffix(all, make([]byte, 1024)) {
		t.Errorf("the pack does not end as a tar does, %v", err)
	}
	want := map[string]string{
		"runpool-sources/archives/one-1.0.tar.gz": "the first",
		"runpool-sources/archives/two-1.0.tar.gz": "the second",
	}
	own, err := recipe.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range own {
		content, err := recipe.ReadFile(one.Name())
		if err != nil {
			t.Fatal(err)
		}
		want["runpool-sources/recipe/"+one.Name()] = string(content)
	}
	here, err := filepath.Glob("*.go")
	if err != nil || len(here) == 0 {
		t.Fatalf("the package has the files %v, %v", here, err)
	}
	for _, name := range here {
		if want["runpool-sources/recipe/"+name] == "" {
			t.Errorf("the recipe lacks %s", name)
		}
	}
	got := open(t, first.Bytes())
	page := got["runpool-sources/README.md"]
	delete(got, "runpool-sources/README.md")
	for name, content := range want {
		if got[name] != content {
			t.Errorf("%s has %d bytes in the pack, and %d here", name, len(got[name]), len(content))
		}
	}
	if len(got) != len(want) {
		t.Errorf("the pack has %d files and not %d", len(got), len(want))
	}
	for _, one := range targets {
		for _, needed := range append([]string{one.image, one.sha256}, commands(one)...) {
			if !strings.Contains(page, needed) {
				t.Errorf("the page does not tell %q", needed)
			}
		}
	}
}

// commands are the steps of an architecture, as a person types them.
func commands(t target) (all []string) {
	for _, s := range steps(t, 1) {
		all = append(all, s.folder+" && "+strings.Join(s.command, " ")+"\n")
	}
	return all
}

func TestAPackThatLacksASourceIsNoPack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		err := pack(t.Context(), &http.Client{Transport: &answers{}}, []Source{made("one", "the first")}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "one 1.0") {
			t.Errorf("the error is %v", err)
		}
	})
}
