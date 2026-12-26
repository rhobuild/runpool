// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package oci

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/opencontainers/go-digest"
)

func TestAnArchiveHasTheImageOfOneArchitecture(t *testing.T) {
	_, l := whole(t)
	var archive bytes.Buffer
	if err := l.Archive("arm64", "here:one", &archive); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for all := tar.NewReader(&archive); ; {
		header, err := all.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if files[header.Name], err = io.ReadAll(all); err != nil {
			t.Fatal(err)
		}
	}
	var of []struct {
		Config           string
		RepoTags, Layers []string
	}
	if err := json.Unmarshal(files["manifest.json"], &of); err != nil {
		t.Fatal(err)
	}
	if len(of) != 1 || len(of[0].RepoTags) != 1 || of[0].RepoTags[0] != "here:one" || len(of[0].Layers) != 2 {
		t.Fatalf("it says %+v", of)
	}
	one, err := l.Image("arm64")
	if err != nil {
		t.Fatal(err)
	}
	want := l.images[digest.Digest(one.Digest)]
	if of[0].Config != "blobs/sha256/"+want.Config.Digest.Encoded() || digest.FromBytes(files[of[0].Config]) != want.Config.Digest {
		t.Errorf("the settings are %s: %s", of[0].Config, files[of[0].Config])
	}
	for n, layer := range of[0].Layers {
		if digest.FromBytes(files[layer]) != want.Layers[n].Digest {
			t.Errorf("the layer %d is %s, and not %s", n+1, layer, want.Layers[n].Digest)
		}
	}
	if len(files) != 4 {
		t.Errorf("it has %d files, and not four", len(files))
	}
	if err := l.Archive("riscv64", "here:one", io.Discard); err == nil {
		t.Error("it gives an image that is not there")
	}
}

// TestALayerThatAnImageHasTwiceIsWrittenOnce: docker load takes no archive with one file
// twice.
func TestALayerThatAnImageHasTwiceIsWrittenOnce(t *testing.T) {
	one := map[string][]byte{"/program": []byte("text")}
	l, err := Scratch(t.TempDir(), map[string]Drawn{"amd64": {Layers: []map[string][]byte{one, one}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if err := l.Archive("amd64", "here:one", &archive); err != nil {
		t.Fatal(err)
	}
	names := map[string]int{}
	for all := tar.NewReader(&archive); ; {
		header, err := all.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names[header.Name]++
	}
	for name, times := range names {
		if times != 1 {
			t.Errorf("%s is there %d times", name, times)
		}
	}
	if len(names) != 3 {
		t.Errorf("it has %v, and not the settings, one layer and manifest.json", names)
	}
}
