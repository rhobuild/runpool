// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package oci reads, serves and draws an image that is kept as files, by the
// image layout of the Open Container Initiative: a folder, or the tar of one
// that docker buildx writes.
//
// It takes the one form that Runpool has: an index of images for Linux, SHA-256,
// and layers that are a tar, plain or by gzip. Another form is an error.
//
// go-containerregistry is the library for this, and Runpool does not link it:
// it opens no tar of a layout, and its registry asks for no credential. What the
// specification itself gives in Go, the types and the names of the kinds, is
// taken from there.
package oci

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/opencontainers/go-digest"
	spec "github.com/opencontainers/image-spec/specs-go/v1"
)

// maxText is the most that an index, a manifest or the settings of an image may
// have. Registries refuse a manifest above it.
const maxText = 4 << 20

// Layout is an index and all that it names.
type Layout struct {
	digest digest.Digest
	index  spec.Index
	images map[digest.Digest]spec.Manifest
	blobs  map[digest.Digest]blob // no other blob is given out
}

// Open reads a layout, and compares every blob that its index names with its
// digest. The files have to stay as they are while the Layout is in use.
func Open(path string) (*Layout, error) {
	l, err := open(path)
	if err != nil {
		return nil, fmt.Errorf("the image at %s: %w", path, err)
	}
	return l, nil
}

func open(path string) (*Layout, error) {
	parts, err := partsOf(path)
	if err != nil {
		return nil, err
	}
	if _, ok := parts[spec.ImageLayoutFile]; !ok {
		return nil, fmt.Errorf("it has no file %s, so it is no layout", spec.ImageLayoutFile)
	}
	var top spec.Index
	if err := parts[spec.ImageIndexFile].decode(&top); err != nil {
		return nil, fmt.Errorf("%s: %w", spec.ImageIndexFile, err)
	}
	if len(top.Manifests) != 1 || top.Manifests[0].MediaType != spec.MediaTypeImageIndex {
		return nil, fmt.Errorf("%s has to name one index of images, and nothing else", spec.ImageIndexFile)
	}
	l := &Layout{digest: top.Manifests[0].Digest, images: map[digest.Digest]spec.Manifest{}, blobs: map[digest.Digest]blob{}}
	if err := l.read(parts, top.Manifests[0], &l.index); err != nil {
		return nil, err
	}
	for _, d := range l.index.Manifests {
		if d.MediaType != spec.MediaTypeImageManifest {
			return nil, fmt.Errorf("its index names %s, which is a %q and no image", d.Digest, d.MediaType)
		}
		if _, ok := l.images[d.Digest]; ok {
			return nil, fmt.Errorf("its index names %s twice", d.Digest)
		}
		var one spec.Manifest
		if err := l.read(parts, d, &one); err != nil {
			return nil, err
		}
		l.images[d.Digest] = one
		for _, d := range append([]spec.Descriptor{one.Config}, one.Layers...) {
			if err := l.take(parts, d); err != nil {
				return nil, err
			}
		}
	}
	return l, nil
}

// Digest is the one of the index, by which the image is pulled on any platform.
func (l *Layout) Digest() string { return l.digest.String() }

// Len is how many images the index names, whatever each one is for.
func (l *Layout) Len() int { return len(l.index.Manifests) }

// Annotations are those of the index.
func (l *Layout) Annotations() map[string]string { return l.index.Annotations }

// partsOf finds the files of a layout, by their paths in it.
func partsOf(name string) (map[string]blob, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }() // it was only read
	if state, err := file.Stat(); err != nil {
		return nil, err
	} else if !state.IsDir() {
		return partsOfTar(file)
	}
	parts := map[string]blob{}
	err = fs.WalkDir(os.DirFS(name), ".", func(inside string, one fs.DirEntry, err error) error {
		if err != nil || !one.Type().IsRegular() {
			return err
		}
		state, err := one.Info()
		if err != nil {
			return err
		}
		parts[inside] = blob{file: filepath.Join(name, filepath.FromSlash(inside)), size: state.Size()}
		return nil
	})
	return parts, err
}

// partsOfTar finds them inside a tar, and copies nothing out of it.
func partsOfTar(file *os.File) (map[string]blob, error) {
	parts := map[string]blob{}
	for all := tar.NewReader(file); ; {
		header, err := all.Next()
		if errors.Is(err, io.EOF) {
			return parts, nil
		}
		if err != nil {
			return nil, err
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		// The reader has taken the header and none of the content. If one
		// ever takes more, no blob has its digest.
		start, err := file.Seek(0, io.SeekCurrent)
		if err != nil {
			return nil, err
		}
		parts[path.Clean(header.Name)] = blob{file: file.Name(), start: start, size: header.Size}
	}
}

// take keeps the blob of a descriptor, once its bytes are seen to be the ones
// that the descriptor names. Images share their layers, so one that was seen is
// not read again.
func (l *Layout) take(parts map[string]blob, d spec.Descriptor) error {
	if d.Digest.Validate() != nil || d.Digest.Algorithm() != digest.SHA256 {
		return fmt.Errorf("%q is no digest of SHA-256", d.Digest)
	}
	b, ok := parts["blobs/sha256/"+d.Digest.Encoded()]
	if !ok {
		return fmt.Errorf("the blob %s is not there", d.Digest)
	}
	if b.size != d.Size {
		return fmt.Errorf("the blob %s has %d bytes and not %d", d.Digest, b.size, d.Size)
	}
	if known, ok := l.blobs[d.Digest]; ok {
		if known.kind != d.MediaType {
			return fmt.Errorf("the blob %s is named as a %q and as a %q", d.Digest, known.kind, d.MediaType)
		}
		return nil
	}
	content, err := b.open()
	if err != nil {
		return err
	}
	defer func() { _ = content.Close() }() // it was only read
	got, err := digest.SHA256.FromReader(content)
	if err != nil {
		return fmt.Errorf("the blob %s: %w", d.Digest, err)
	}
	if got != d.Digest {
		return fmt.Errorf("the blob %s has the bytes of %s", d.Digest, got)
	}
	b.kind = d.MediaType
	l.blobs[d.Digest] = b
	return nil
}

// read takes a blob that is a text and decodes it.
func (l *Layout) read(parts map[string]blob, d spec.Descriptor, into any) error {
	if err := l.take(parts, d); err != nil {
		return err
	}
	if err := l.blobs[d.Digest].decode(into); err != nil {
		return fmt.Errorf("the blob %s: %w", d.Digest, err)
	}
	return nil
}

// blob is where some bytes are: a file, or a part of a tar.
type blob struct {
	kind        string
	file        string
	start, size int64
}

func (b blob) open() (content, error) {
	file, err := os.Open(b.file)
	if err != nil {
		return content{}, err
	}
	return content{io.NewSectionReader(file, b.start, b.size), file}, nil
}

type content struct {
	*io.SectionReader
	io.Closer
}

func (b blob) decode(into any) error {
	if b.size > maxText {
		return fmt.Errorf("it has %d bytes, and %d is the most", b.size, maxText)
	}
	from, err := b.open()
	if err != nil {
		return err
	}
	defer func() { _ = from.Close() }() // it was only read
	text, err := io.ReadAll(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(text, into) //nolint:forbidigo // the specification asks a reader to take fields that it does not know
}
