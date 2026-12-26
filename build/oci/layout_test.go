// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package oci

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"
	spec "github.com/opencontainers/image-spec/specs-go/v1"
)

// The two files at the root of a layout.
const entry, mark = spec.ImageIndexFile, spec.ImageLayoutFile

// whole is an image for two architectures, with all that an image says.
func whole(t *testing.T) (folder string, l *Layout) {
	t.Helper()
	folder = t.TempDir()
	all := map[string]Drawn{}
	for _, architecture := range []string{"amd64", "arm64"} {
		all[architecture] = Drawn{
			Image: Image{User: "0", Labels: map[string]string{"of": architecture}, Entrypoint: []string{"/program"}, Command: []string{"serve"}},
			Layers: []map[string][]byte{
				{"/program": []byte("an older one"), "/etc/base": []byte("base")},
				{"/program": []byte("the one for " + architecture)},
			},
		}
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
	if err := to.AddFS(os.DirFS(folder)); err != nil {
		t.Fatal(err)
	}
	if err := to.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "image.tar")
	put(t, path, all.Bytes())
	return path
}

// typed gives the tar that `tar -c .` makes in the folder of a layout.
func typed(t *testing.T, folder string) string {
	t.Helper()
	var all bytes.Buffer
	to := tar.NewWriter(&all)
	from := os.DirFS(folder)
	if err := fs.WalkDir(from, ".", func(name string, one fs.DirEntry, err error) error {
		if err != nil || one.IsDir() {
			return err
		}
		content, err := fs.ReadFile(from, name)
		if err != nil {
			return err
		}
		if err := to.WriteHeader(&tar.Header{Name: "./" + name, Mode: 0o644, Size: int64(len(content))}); err != nil {
			return err
		}
		_, err = to.Write(content)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := to.Close(); err != nil {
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
	for _, path := range []string{folder, packed(t, folder), typed(t, folder)} {
		l, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if l.Digest() != drawn.Digest() || !maps.Equal(l.Annotations(), map[string]string{"version": "2"}) {
			t.Errorf("%s is %s, with %v", path, l.Digest(), l.Annotations())
		}
		image, err := l.Image("arm64")
		if err != nil {
			t.Fatal(err)
		}
		if image.User != "0" || image.Labels["of"] != "arm64" || !slices.Equal(image.Entrypoint, []string{"/program"}) || !slices.Equal(image.Command, []string{"serve"}) {
			t.Errorf("the image of %s says %+v", path, image)
		}
		files, err := image.Files()
		if err != nil {
			t.Fatal(err)
		}
		if want := digest.FromString("the one for arm64").Encoded(); len(files) != 2 || files[1].SHA256 != want {
			t.Errorf("the image of %s has %+v, and its program is %s", path, files, want)
		}
		if _, err := l.Image("riscv64"); err == nil {
			t.Error("an architecture that the image has not is given")
		}
	}
}

// TestABlobIsWhatItsDigestSays changes one letter of each blob in turn, and then
// takes the blob away.
func TestABlobIsWhatItsDigestSays(t *testing.T) {
	folder, _ := whole(t)
	blobs, err := filepath.Glob(filepath.Join(folder, "blobs", "sha256", "*"))
	if err != nil || len(blobs) != 8 {
		t.Fatalf("there are %d blobs and not 8, %v", len(blobs), err)
	}
	for _, path := range blobs {
		right, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		wrong := bytes.Clone(right)
		// A capital in the first name of a text, or the date in the head of a
		// gzip: whoever decodes either finds nothing wrong.
		if wrong[0] == '{' {
			wrong[2] -= 'a' - 'A'
		} else {
			wrong[4]++
		}
		put(t, path, wrong)
		for _, form := range []string{folder, packed(t, folder)} {
			if _, err := Open(form); err == nil || !strings.Contains(err.Error(), filepath.Base(path)) {
				t.Errorf("a blob with other bytes gives the error %v", err)
			}
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(folder); err == nil || !strings.Contains(err.Error(), "is not there") {
			t.Errorf("a blob that is missing gives the error %v", err)
		}
		// A link says where other bytes are, and a layout has its own.
		if err := os.Symlink(filepath.Join(folder, spec.ImageIndexFile), path); err != nil {
			t.Fatal(err)
		}
		for _, form := range []string{folder, packed(t, folder)} {
			if _, err := Open(form); err == nil || !strings.Contains(err.Error(), "is not there") {
				t.Errorf("a blob that is a link gives the error %v", err)
			}
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		put(t, path, right)
	}
	if _, err := Open(folder); err != nil {
		t.Errorf("the right blobs are refused: %v", err)
	}
}

// texts is a layout with these files, and with these blobs under their digests.
func texts(t testing.TB, files map[string]string, blobs ...string) string {
	t.Helper()
	folder := t.TempDir()
	if err := os.MkdirAll(filepath.Join(folder, "blobs", "sha256"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, one := range blobs {
		files["blobs/sha256/"+digest.FromString(one).Encoded()] = one
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(folder, filepath.FromSlash(name)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

// naming is the text of an index of one blob.
func naming(kind, blob string) string {
	return fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":%q,"digest":%q,"size":%d,"platform":{"os":"linux","architecture":"arm64"}}]}`,
		kind, digest.FromString(blob), len(blob))
}

func TestWhatIsNoImageIsRefused(t *testing.T) {
	const none = `{"schemaVersion":2,"manifests":[]}`
	two := `{"manifests":[` + described(spec.MediaTypeImageIndex, none) + "," + described(spec.MediaTypeImageIndex, none) + `]}`
	image := `{"config":` + described(spec.MediaTypeImageConfig, "{}") + `}`
	twice := `{"manifests":[` + described(spec.MediaTypeImageManifest, image) + "," + described(spec.MediaTypeImageManifest, image) + `]}`
	short := strings.Replace(naming(spec.MediaTypeImageIndex, none), fmt.Sprintf(`"size":%d`, len(none)), `"size":1`, 1)
	for _, test := range []struct {
		name  string
		files map[string]string
		blobs []string
		says  string
	}{
		{"no mark", map[string]string{entry: naming(spec.MediaTypeImageIndex, none)}, []string{none}, "it is no layout"},
		{"no index", map[string]string{mark: "{}"}, nil, entry},
		{"nothing named", map[string]string{mark: "{}", entry: none}, nil, "one index"},
		{"two indexes", map[string]string{mark: "{}", entry: two}, []string{none}, "one index"},
		{"an image with no index", map[string]string{mark: "{}", entry: naming(spec.MediaTypeImageManifest, "{}")}, []string{"{}"}, "one index"},
		{"a digest that is a path", map[string]string{mark: "{}", entry: strings.Replace(naming(spec.MediaTypeImageIndex, none), "sha256:", "sha256:../", 1)}, []string{none}, "no digest"},
		{"a digest of another kind", map[string]string{mark: "{}", entry: strings.Replace(naming(spec.MediaTypeImageIndex, none), digest.FromString(none).String(), digest.SHA512.FromString(none).String(), 1)}, []string{none}, "no digest of SHA-256"},
		{"another size", map[string]string{mark: "{}", entry: short}, []string{none}, "and not 1"},
		{"no text", map[string]string{mark: "{}", entry: naming(spec.MediaTypeImageIndex, "[")}, []string{"["}, "JSON"},
		{"an image twice", map[string]string{mark: "{}", entry: naming(spec.MediaTypeImageIndex, twice)}, []string{twice, image, "{}"}, "twice"},
		{"an index in the index", map[string]string{mark: "{}", entry: naming(spec.MediaTypeImageIndex, naming(spec.MediaTypeImageIndex, none))}, []string{none, naming(spec.MediaTypeImageIndex, none)}, "no image"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := Open(texts(t, test.files, test.blobs...)); err == nil || !strings.Contains(err.Error(), test.says) {
				t.Errorf("the error is %v, and has to say %q", err, test.says)
			}
		})
	}
	if _, err := Open(filepath.Join(t.TempDir(), "nothing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a path with nothing gives the error %v", err)
	}
}

func TestATextHasALimit(t *testing.T) {
	long := `{"schemaVersion":2,"manifests":[]` + strings.Repeat(" ", maxText) + `}`
	folder := texts(t, map[string]string{mark: "{}", entry: naming(spec.MediaTypeImageIndex, long)}, long)
	if _, err := Open(folder); err == nil || !strings.Contains(err.Error(), "is the most") {
		t.Errorf("an index of %d bytes gives the error %v", len(long), err)
	}
}

// described is the text of the descriptor of a blob.
func described(kind, blob string) string {
	return fmt.Sprintf(`{"mediaType":%q,"digest":%q,"size":%d}`, kind, digest.FromString(blob), len(blob))
}

// TestTheSettingsAreOfTheirImage: Docker takes a layer that it has already by
// the name that the settings give it, so another name there is another image.
func TestTheSettingsAreOfTheirImage(t *testing.T) {
	const right = `{"architecture":"arm64","os":"linux","rootfs":{"type":"layers","diff_ids":[%q]}}`
	// Many programs fill a tar up to a round size, and that is of the layer too.
	one := string(layer(t, file("program"))) + strings.Repeat("\x00", 8<<10)
	own := digest.FromString(one)
	for _, test := range []struct{ name, settings, says string }{
		{"right", fmt.Sprintf(right, own), ""},
		{"another layer", fmt.Sprintf(right, digest.FromString("another")), "the settings name"},
		{"no layer", strings.Replace(right, "%q", "", 1), "its settings name 0"},
		{"a layer more", strings.Replace(fmt.Sprintf(right, own), "[", fmt.Sprintf("[%q,", own), 1), "its settings name 2"},
		{"another architecture", fmt.Sprintf(strings.Replace(right, "arm64", "amd64", 1), own), "linux/amd64"},
		{"another system", fmt.Sprintf(strings.Replace(right, "linux", "windows", 1), own), "windows/arm64"},
	} {
		t.Run(test.name, func(t *testing.T) {
			image := `{"config":` + described(spec.MediaTypeImageConfig, test.settings) + `,"layers":[` + described(spec.MediaTypeImageLayer, one) + `]}`
			of := naming(spec.MediaTypeImageManifest, image)
			l, err := Open(texts(t, map[string]string{mark: "{}", entry: naming(spec.MediaTypeImageIndex, of)}, of, image, test.settings, one))
			if err != nil {
				t.Fatal(err)
			}
			read, err := l.Image("arm64")
			if err == nil {
				_, err = read.Files()
			}
			if (err == nil) != (test.says == "") || err != nil && !strings.Contains(err.Error(), test.says) {
				t.Errorf("the error is %v, and has to say %q", err, test.says)
			}
		})
	}
}

func TestAPlatformHasOneImage(t *testing.T) {
	arm64, other := &spec.Platform{OS: "linux", Architecture: "arm64"}, &spec.Platform{OS: "windows", Architecture: "arm64"}
	l := &Layout{index: spec.Index{Manifests: []spec.Descriptor{
		{Digest: "sha256:a", Platform: arm64}, {Digest: "sha256:b", Platform: arm64}, {Digest: "sha256:c", Platform: other}, {Digest: "sha256:d"},
	}}}
	if _, err := l.Image("arm64"); err == nil || !strings.Contains(err.Error(), "2 images") {
		t.Errorf("the error is %v", err)
	}
}

// TestABlobIsNamedAsOneKind: the kind says how a layer is read and at which
// address the registry gives a blob, so there is one for each.
func TestABlobIsNamedAsOneKind(t *testing.T) {
	for _, test := range []struct{ name, layers, says string }{
		{"a layer twice", described(spec.MediaTypeImageLayer, "a") + "," + described(spec.MediaTypeImageLayer, "a"), ""},
		{"a layer of two kinds", described(spec.MediaTypeImageLayer, "a") + "," + described(spec.MediaTypeImageLayerGzip, "a"), "is named as"},
	} {
		image := `{"config":` + described(spec.MediaTypeImageConfig, "{}") + `,"layers":[` + test.layers + `]}`
		of := naming(spec.MediaTypeImageManifest, image)
		_, err := Open(texts(t, map[string]string{mark: "{}", entry: naming(spec.MediaTypeImageIndex, of)}, of, image, "{}", "a"))
		if (err == nil) != (test.says == "") || err != nil && !strings.Contains(err.Error(), test.says) {
			t.Errorf("%s: the error is %v", test.name, err)
		}
	}
}

// FuzzManifest gives any text for the manifest of an image. Whatever it names,
// no blob is given out but those of the layout.
func FuzzManifest(f *testing.F) {
	const layer = "no tar"
	words := fmt.Sprintf(`{"architecture":"arm64","os":"linux","rootfs":{"diff_ids":[%q]}}`, digest.FromString(layer))
	f.Add([]byte(`{"schemaVersion":2,"config":` + described(spec.MediaTypeImageConfig, words) + `,"layers":[` + described(spec.MediaTypeImageLayer, layer) + `]}`))
	f.Add([]byte(`{"config":` + described(spec.MediaTypeImageLayer, layer) + `,"layers":null}`))
	f.Add([]byte(`{"config":{"digest":"sha256:../../index.json","size":-1}}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, manifest []byte) {
		of := naming(spec.MediaTypeImageManifest, string(manifest))
		l, err := Open(texts(t, map[string]string{mark: "{}", entry: naming(spec.MediaTypeImageIndex, of)}, of, string(manifest), words, layer))
		if err != nil {
			return
		}
		for name, b := range l.blobs {
			from, err := b.open()
			if err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(from)
			if err := errors.Join(err, from.Close()); err != nil || digest.FromBytes(got) != name {
				t.Errorf("%s is given out as %s, %v", digest.FromBytes(got), name, err)
			}
		}
		image, err := l.Image("arm64")
		if err != nil {
			return
		}
		if _, err := image.Files(); err == nil && len(image.layers) > 0 {
			t.Error("a layer that is no tar was read")
		}
	})
}
