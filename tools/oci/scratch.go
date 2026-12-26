// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package oci

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/opencontainers/go-digest"
	"github.com/opencontainers/image-spec/specs-go"
	spec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/rhobuild/runpool/v2/internal/atomicfile"
)

// Drawn is an image that a test makes up.
type Drawn struct {
	Image Image // but for its digest, which comes of the rest
	// Layers have the content of each file by its path, the lowest first. All
	// of them are of root, and may be run.
	Layers []map[string][]byte
	// Packed are the layers over those, each one a tar already, for a file that has
	// other rights, another owner or a time.
	Packed [][]byte
}

// Scratch writes in a folder the layout of an image for each architecture, with
// no compiler, no Docker and no base, and opens it.
func Scratch(folder string, all map[string]Drawn, annotations map[string]string) (*Layout, error) {
	layers := map[string][][]byte{}
	for architecture, one := range all {
		for _, files := range one.Layers {
			packed, err := pack(files)
			if err != nil {
				return nil, err
			}
			layers[architecture] = append(layers[architecture], packed)
		}
		layers[architecture] = append(layers[architecture], one.Packed...)
	}
	return draw(folder, all, layers, annotations)
}

// pack makes the tar of a layer.
func pack(files map[string][]byte) ([]byte, error) {
	var packed bytes.Buffer
	to := tar.NewWriter(&packed)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		header := &tar.Header{Typeflag: tar.TypeReg, Name: strings.TrimPrefix(name, "/"), Mode: 0o755, Size: int64(len(files[name]))}
		if err := to.WriteHeader(header); err != nil {
			return nil, err
		}
		if _, err := to.Write(files[name]); err != nil {
			return nil, err
		}
	}
	err := to.Close()
	return packed.Bytes(), err
}

// draw writes the layout, from the tar of each layer.
func draw(folder string, all map[string]Drawn, layers map[string][][]byte, annotations map[string]string) (*Layout, error) {
	d := drawing(filepath.Join(folder, "blobs", "sha256"))
	if err := os.MkdirAll(string(d), 0o755); err != nil {
		return nil, err
	}
	of := spec.Index{Versioned: version, MediaType: spec.MediaTypeImageIndex, Annotations: annotations}
	for _, architecture := range slices.Sorted(maps.Keys(all)) {
		one, err := d.image(architecture, all[architecture].Image, layers[architecture])
		if err != nil {
			return nil, err
		}
		of.Manifests = append(of.Manifests, one)
	}
	top, err := d.text(spec.MediaTypeImageIndex, of)
	if err != nil {
		return nil, err
	}
	for name, text := range map[string]any{
		spec.ImageIndexFile:  spec.Index{Versioned: version, MediaType: spec.MediaTypeImageIndex, Manifests: []spec.Descriptor{top}},
		spec.ImageLayoutFile: spec.ImageLayout{Version: spec.ImageLayoutVersion},
	} {
		if err := write(filepath.Join(folder, name), text); err != nil {
			return nil, err
		}
	}
	return Open(folder)
}

// version is that of the form of an index and of a manifest.
var version = specs.Versioned{SchemaVersion: 2}

// drawing is the folder where the blobs of a layout go.
type drawing string

func (d drawing) image(architecture string, from Image, layers [][]byte) (spec.Descriptor, error) {
	platform := spec.Platform{Architecture: architecture, OS: "linux"}
	config := from.Rest
	config.User, config.Labels, config.Entrypoint, config.Cmd = from.User, from.Labels, from.Entrypoint, from.Command
	s := spec.Image{
		Platform: platform,
		Config:   config,
		RootFS:   spec.RootFS{Type: "layers", DiffIDs: []digest.Digest{}},
	}
	one := spec.Manifest{Versioned: version, MediaType: spec.MediaTypeImageManifest, Layers: []spec.Descriptor{}}
	for _, plain := range layers {
		var small bytes.Buffer
		to := gzip.NewWriter(&small)
		if _, err := to.Write(plain); err != nil {
			return spec.Descriptor{}, err
		}
		if err := to.Close(); err != nil {
			return spec.Descriptor{}, err
		}
		layer, err := d.blob(spec.MediaTypeImageLayerGzip, small.Bytes())
		if err != nil {
			return spec.Descriptor{}, err
		}
		s.RootFS.DiffIDs = append(s.RootFS.DiffIDs, digest.FromBytes(plain))
		one.Layers = append(one.Layers, layer)
	}
	var err error
	if one.Config, err = d.text(spec.MediaTypeImageConfig, s); err != nil {
		return spec.Descriptor{}, err
	}
	made, err := d.text(spec.MediaTypeImageManifest, one)
	made.Platform = &platform
	return made, err
}

func (d drawing) text(kind string, content any) (spec.Descriptor, error) {
	text, err := json.Marshal(content)
	if err != nil {
		return spec.Descriptor{}, err
	}
	return d.blob(kind, text)
}

func (d drawing) blob(kind string, content []byte) (spec.Descriptor, error) {
	one := spec.Descriptor{MediaType: kind, Digest: digest.FromBytes(content), Size: int64(len(content))}
	return one, atomicfile.Replace(filepath.Join(string(d), one.Digest.Encoded()), content, 0o644, -1, -1)
}

func write(path string, content any) error {
	text, err := json.Marshal(content)
	if err != nil {
		return err
	}
	return atomicfile.Replace(path, text, 0o644, -1, -1)
}
