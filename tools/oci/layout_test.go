// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package oci

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"
	spec "github.com/opencontainers/image-spec/specs-go/v1"
)

// whole is an image for two architectures. Each one has a layer twice.
func whole(t *testing.T) (folder string, l *Layout) {
	t.Helper()
	folder = t.TempDir()
	all := map[string]Drawn{}
	for _, architecture := range []string{"amd64", "arm64"} {
		program := map[string][]byte{"/program": []byte("the one for " + architecture)}
		all[architecture] = Drawn{Image: Image{User: "0", Entrypoint: []string{"/program"}}, Layers: []map[string][]byte{program, program}}
	}
	l, err := Scratch(folder, all, map[string]string{"version": "2"})
	if err != nil {
		t.Fatal(err)
	}
	return folder, l
}

// packed gives the tar of a layout, as docker buildx leaves it.
func packed(t *testing.T, folder string) string {
	t.Helper()
	var all bytes.Buffer
	to := tar.NewWriter(&all)
	if err := errors.Join(to.AddFS(os.DirFS(folder)), to.Close()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "image.tar")
	put(t, path, all.Bytes())
	return path
}

func put(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAFolderAndItsTarAreTheSameImage(t *testing.T) {
	folder, drawn := whole(t)
	for _, path := range []string{folder, packed(t, folder)} {
		l, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		image, err := l.Image("arm64")
		if err != nil {
			t.Fatal(err)
		}
		if l.Digest() != drawn.Digest() || l.Annotations()["version"] != "2" || image.User != "0" || !slices.Equal(image.Entrypoint, []string{"/program"}) {
			t.Errorf("%s is %s, with %v, and says %+v", path, l.Digest(), l.Annotations(), image)
		}
		files, err := image.Files()
		if want := digest.FromString("the one for arm64").Encoded(); err != nil || len(files) != 1 || files[0].SHA256 != want {
			t.Errorf("the image of %s has %+v, %v, and its program is %s", path, files, err, want)
		}
		if _, err := l.Image("riscv64"); err == nil {
			t.Error("an architecture that the image has not is given")
		}
	}
}

// TestABlobIsWhatItsDigestSays changes one letter of each blob in turn, and then takes
// the blob away.
func TestABlobIsWhatItsDigestSays(t *testing.T) {
	folder, _ := whole(t)
	blobs, err := filepath.Glob(filepath.Join(folder, "blobs", "sha256", "*"))
	if err != nil || len(blobs) != 7 {
		t.Fatalf("there are %d blobs and not 7, %v", len(blobs), err)
	}
	for _, path := range blobs {
		right, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		wrong := bytes.Clone(right)
		wrong[4] ^= ' ' // the case of a letter, or the date in the head of a gzip, which nobody misses
		put(t, path, wrong)
		if _, err := Open(folder); err == nil {
			t.Errorf("%s has other bytes and is read", path)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(folder); err == nil || !strings.Contains(err.Error(), "is not there") {
			t.Errorf("a blob that is missing gives the error %v", err)
		}
		put(t, path, right)
	}
}

// TestTheSettingsAreOfTheirImage: Docker takes a layer that it has already by the name
// that the settings give it, so another name there is another image.
func TestTheSettingsAreOfTheirImage(t *testing.T) {
	described := func(kind, blob string) string {
		return fmt.Sprintf(`"mediaType":%q,"digest":%q,"size":%d`, kind, digest.FromString(blob), len(blob))
	}
	// Many programs fill a tar up to a round size, and that is of the layer too.
	one := string(layer(t, file("program"))) + strings.Repeat("\x00", 8<<10)
	own := digest.FromString(one).String()
	for _, test := range []struct{ name, architecture, layers, says string }{
		{"right", "arm64", `"` + own + `"`, ""},
		{"another layer", "arm64", `"` + digest.FromString("another").String() + `"`, "the settings name"},
		{"no layer", "arm64", "", "its settings name 0"},
		{"another architecture", "amd64", `"` + own + `"`, "linux/amd64"},
	} {
		settings := fmt.Sprintf(`{"architecture":%q,"os":"linux","rootfs":{"type":"layers","diff_ids":[%s]}}`, test.architecture, test.layers)
		image := `{"config":{` + described(spec.MediaTypeImageConfig, settings) + `},"layers":[{` + described(spec.MediaTypeImageLayer, one) + `}]}`
		index := `{"manifests":[{` + described(spec.MediaTypeImageManifest, image) + `,"platform":{"os":"linux","architecture":"arm64"}}]}`
		folder := t.TempDir()
		put(t, filepath.Join(folder, spec.ImageLayoutFile), []byte("{}"))
		put(t, filepath.Join(folder, spec.ImageIndexFile), []byte(`{"manifests":[{`+described(spec.MediaTypeImageIndex, index)+`}]}`))
		if err := os.MkdirAll(filepath.Join(folder, "blobs", "sha256"), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, blob := range []string{index, image, settings, one} {
			put(t, filepath.Join(folder, "blobs", "sha256", digest.FromString(blob).Encoded()), []byte(blob))
		}
		l, err := Open(folder)
		if err != nil {
			t.Fatal(err)
		}
		read, err := l.Image("arm64")
		if err == nil {
			_, err = read.Files()
		}
		if (err == nil) != (test.says == "") || err != nil && !strings.Contains(err.Error(), test.says) {
			t.Errorf("%s: the error is %v, and has to say %q", test.name, err, test.says)
		}
	}
}
