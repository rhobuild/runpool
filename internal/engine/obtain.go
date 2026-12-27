// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Obtain gives the image that a job runs from, for an architecture in the words of
// Go: the one that this machine has or, when it has none, the one that its registry
// gives. So one that somebody removed comes back. The name has a digest. Whoever
// follows a tag asks for its Digest, and writes it behind the tag after an @. Two may
// ask at once for the same image.
func Obtain(ctx context.Context, from interface {
	Image(ctx context.Context, name string) (Image, error)
	Pull(ctx context.Context, name, architecture string, login *Login) (Image, error)
}, name, architecture string, login *Login) (Image, error) {
	// The machine may have other bytes under a tag, and no registry knows an ID.
	if _, digest, _ := strings.Cut(name, "@"); !Pinned(digest) {
		return Image{}, fmt.Errorf("the image %q is named with no digest, by which alone its registry gives the same one again", name)
	}
	have, err := from.Image(ctx, name)
	if err == nil && have.Architecture == architecture {
		return have, nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Image{}, err
	}
	brought, err := from.Pull(ctx, name, architecture, login)
	if err != nil {
		// An engine may tell a login that is refused as an image that is not there, so
		// this says what was asked and gives no reason.
		with := "no login"
		if login != nil {
			with = "the login of the registry " + login.Registry
		}
		return Image{}, fmt.Errorf("obtain an image with %s: %w", with, err)
	}
	return brought, nil
}
