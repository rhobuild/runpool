// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
	"github.com/google/go-containerregistry/pkg/v1/validate"
)

// open unpacks the tar of an image layout in a folder and gives the index that it
// holds, once each part of it has the bytes that its digest names.
func open(archive, folder, digest string) (v1.ImageIndex, error) {
	if err := unpack(archive, folder); err != nil {
		return nil, err
	}
	whole, err := layout.ImageIndexFromPath(folder)
	if err != nil {
		return nil, err
	}
	top, err := whole.IndexManifest()
	if err != nil {
		return nil, err
	}
	if len(top.Manifests) != 1 {
		return nil, fmt.Errorf("the layout names %d images, and it has to name one index", len(top.Manifests))
	}
	if got := top.Manifests[0].Digest.String(); got != digest {
		return nil, fmt.Errorf("it is %s, and the one that was proved is %s. Release the image of the run that proved it", got, digest)
	}
	index, err := whole.ImageIndex(top.Manifests[0].Digest)
	if err != nil {
		return nil, err
	}
	return index, validate.Index(index)
}

// unpack writes the files of a tar in a folder, and nothing outside it.
func unpack(archive, folder string) (err error) {
	from, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer func() { _ = from.Close() }() // it was only read
	root, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	for all := tar.NewReader(from); ; {
		header, err := all.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if header.Typeflag != tar.TypeReg {
			continue // a layout is its files
		}
		file := filepath.FromSlash(path.Clean(header.Name))
		if err := root.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return err
		}
		to, err := root.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, err = io.Copy(to, all)
		if err := errors.Join(err, to.Close()); err != nil {
			return err
		}
	}
}

// registry is where the image goes. Its library asks again by itself for what failed:
// a layer, a manifest and a tag are each written at a name that says what they are, so
// the second time writes what the first did.
type registry struct {
	name    name.Repository
	options []remote.Option
}

func registryOf(a asked, transport http.RoundTripper) (registry, error) {
	at, err := name.NewRepository("ghcr.io/"+strings.ToLower(a.repository), name.StrictValidation)
	return registry{at, []remote.Option{
		remote.WithAuth(&authn.Basic{Username: a.actor, Password: a.credential()}), remote.WithTransport(transport),
	}}, err
}

func (r registry) with(ctx context.Context) []remote.Option {
	return append([]remote.Option{remote.WithContext(ctx)}, r.options...)
}

// tag is the one of a version, which has no v there: images write a version so.
func (r registry) tag(version string) name.Tag { return r.name.Tag(strings.TrimPrefix(version, "v")) }

// digest gives the one of what the registry has at a name, or nothing.
func (r registry) digest(ctx context.Context, of name.Reference) (string, error) {
	there, err := remote.Head(of, r.with(ctx)...)
	if one, ok := errors.AsType[*transport.Error](err); ok && one.StatusCode == http.StatusNotFound {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("ask for %s: %w", of, err)
	}
	return there.Digest.String(), nil
}

// pushed asks for the index alone: it goes last, once all that it names is there.
func (p *publication) pushed(ctx context.Context) (bool, error) {
	there, err := p.registry.digest(ctx, p.registry.name.Digest(p.digest))
	return there != "", err
}

func (p *publication) push(ctx context.Context) error {
	return remote.WriteIndex(p.registry.name.Digest(p.digest), p.image, p.registry.with(ctx)...)
}

// named says whether the tag of the image is there, on this image.
func (p *publication) named(ctx context.Context) (bool, error) {
	tag := p.registry.tag(p.version)
	there, err := p.registry.digest(ctx, tag)
	if err == nil && there != "" && there != p.digest {
		err = fmt.Errorf("%s is %s, and this release is %s. Whoever pulled that version has the first one, so it stays: take the next version", tag, there, p.digest)
	}
	return there != "", err
}

func (p *publication) name(ctx context.Context) error {
	return remote.Tag(p.registry.tag(p.version), p.image, p.registry.with(ctx)...)
}
