// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package oci

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"io"

	"github.com/opencontainers/go-digest"
)

// Archive writes the image of one architecture as the tar that docker load takes,
// under a name. An engine takes a whole layout only when containerd keeps its images,
// and this one always.
func (l *Layout) Archive(architecture, name string, to io.Writer) error {
	i, err := l.Image(architecture)
	if err != nil {
		return err
	}
	one := l.images[digest.Digest(i.Digest)]
	all := tar.NewWriter(to)
	file := func(d digest.Digest) string { return "blobs/sha256/" + d.Encoded() }
	written := map[digest.Digest]bool{} // an image may have one layer twice
	give := func(d digest.Digest) error {
		if written[d] {
			return nil
		}
		written[d] = true
		b := l.blobs[d]
		from, err := b.open()
		if err != nil {
			return err
		}
		defer func() { _ = from.Close() }() // it was only read
		if err := all.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: file(d), Mode: 0o644, Size: b.size}); err != nil {
			return err
		}
		_, err = io.Copy(all, from)
		return err
	}
	of := struct {
		Config   string
		RepoTags []string
		Layers   []string
	}{Config: file(one.Config.Digest), RepoTags: []string{name}}
	if err := give(one.Config.Digest); err != nil {
		return err
	}
	for _, d := range one.Layers {
		if err := give(d.Digest); err != nil {
			return err
		}
		of.Layers = append(of.Layers, file(d.Digest))
	}
	text, err := json.Marshal([]any{of})
	if err != nil {
		return err
	}
	if err := all.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "manifest.json", Mode: 0o644, Size: int64(len(text))}); err != nil {
		return err
	}
	_, err = all.Write(text)
	return errors.Join(err, all.Close())
}
