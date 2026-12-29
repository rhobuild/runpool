// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/distribution/reference"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// picture is an image with its programs, by the path that starts each one.
type picture struct {
	engine.Image
	name     string // the one with its digest; empty when it came from no registry
	programs map[string]Program
}

// served is an image that a registry has under a tag.
type served struct {
	picture
	tag   string
	login *engine.Login
}

// Add puts on this machine an image that came from no registry, and gives its
// ID.
func (e *Engine) Add(image engine.Image, programs map[string]Program) (id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	image.ID, image.Digest = "sha256:"+e.next(), ""
	e.images = append(e.images, &picture{Image: image, programs: programs})
	return image.ID
}

// Publish puts an image in the registry that a tag names, and gives its name
// with its digest. The tag leaves the image that had it. With a login, only that
// one may ask for it.
func (e *Engine) Publish(tag string, image engine.Image, programs map[string]Program, login *engine.Login) (name string) {
	e.t.Helper()
	named, err := reference.ParseNormalizedNamed(tag)
	if err != nil {
		e.t.Fatalf("publish %q: %v", tag, err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	image.ID, image.Digest, image.Names = "sha256:"+e.next(), "sha256:"+e.next(), nil
	name = reference.TrimNamed(named).String() + "@" + image.Digest
	e.served = append(e.served, &served{
		picture: picture{Image: image, name: name, programs: programs}, tag: reference.TagNameOnly(named).String(), login: login,
	})
	return name
}

// Retag gives a tag to an image that its registry has by the name that Publish gave,
// as when somebody goes back to one of before.
func (e *Engine) Retag(tag, name string) {
	e.t.Helper()
	named, err := reference.ParseNormalizedNamed(tag)
	if err != nil {
		e.t.Fatalf("give the tag %q: %v", tag, err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	i := slices.IndexFunc(e.served, func(s *served) bool { return s.name == name })
	if i < 0 || !strings.HasPrefix(name, reference.TrimNamed(named).String()+"@") {
		e.t.Fatalf("the registry of %s has no image %s", tag, name)
	}
	again := *e.served[i]
	again.tag = reference.TagNameOnly(named).String()
	e.served = append(e.served, &again)
}

func (e *Engine) Digest(ctx context.Context, tag string, login *engine.Login) (string, error) {
	return ask(ctx, e, Digest, func(context.Context) (string, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		found, err := e.lookUp(tag, login)
		if err != nil {
			return "", err
		}
		return found.Digest, nil
	})
}

// lookUp asks the registry of a name for what it has, by its tag or its digest.
func (e *Engine) lookUp(name string, login *engine.Login) (*served, error) {
	named, err := reference.ParseNormalizedNamed(name)
	if err != nil {
		return nil, fmt.Errorf("the image %q: %w", name, err)
	}
	registry := reference.Domain(named)
	if login != nil && login.Registry != registry {
		return nil, fmt.Errorf("the image %q is of the registry %s, and the login is of %s", name, registry, login.Registry)
	}
	whole := wholeName(named)
	for _, s := range slices.Backward(e.served) {
		if s.tag != whole && s.name != whole {
			continue
		}
		if s.login != nil && (login == nil || !login.User.Equal(s.login.User) || !login.Password.Equal(s.login.Password)) {
			return nil, fmt.Errorf("the registry %s refuses the image %q to this login", registry, name)
		}
		return s, nil
	}
	return nil, fmt.Errorf("the image %q in its registry: %w", name, engine.ErrNotFound)
}

// wholeName writes out what a name leaves unsaid. One with a digest loses its
// tag, which says nothing beside it.
func wholeName(named reference.Named) string {
	if with, ok := named.(reference.Digested); ok {
		return reference.TrimNamed(named).String() + "@" + with.Digest().String()
	}
	return reference.TagNameOnly(named).String()
}

func (e *Engine) Image(ctx context.Context, name string) (engine.Image, error) {
	return ask(ctx, e, Image, func(context.Context) (engine.Image, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		if found := e.imageOf(name); found != nil {
			return found.Image, nil
		}
		return engine.Image{}, fmt.Errorf("the image %q: %w", name, engine.ErrNotFound)
	})
}

// imageOf finds an image of this machine by its ID, or by any of its names.
func (e *Engine) imageOf(name string) *picture {
	whole := name
	if named, err := reference.ParseNormalizedNamed(name); err == nil {
		whole = wholeName(named)
	}
	for _, one := range e.images {
		if one.ID == name || one.name == whole || slices.Contains(one.Names, name) {
			return one
		}
	}
	return nil
}

func (e *Engine) Pull(ctx context.Context, name, architecture string, login *engine.Login) (engine.Image, error) {
	return ask(ctx, e, Pull, func(context.Context) (engine.Image, error) {
		if named, err := reference.ParseNormalizedNamed(name); err != nil {
			return engine.Image{}, fmt.Errorf("pull %q: %w", name, err)
		} else if _, ok := named.(reference.Digested); !ok {
			return engine.Image{}, fmt.Errorf("pull %q: a tag may have other bytes tomorrow, and only a digest serves", name)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		found, err := e.lookUp(name, login)
		if err != nil {
			return engine.Image{}, err
		}
		if found.Architecture != architecture {
			return engine.Image{}, fmt.Errorf("pull %q: %w: it is for %s, and this machine wants %s", name, engine.ErrOtherArchitecture, found.Architecture, architecture)
		}
		if e.imageOf(found.ID) == nil {
			e.images = append(e.images, &found.picture)
		}
		return found.Image, nil
	})
}

func (e *Engine) Images(ctx context.Context) ([]engine.Image, error) {
	return ask(ctx, e, Images, func(context.Context) (all []engine.Image, err error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		for _, one := range e.images {
			all = append(all, one.Image)
		}
		return all, nil
	})
}

func (e *Engine) RemoveImage(ctx context.Context, id string) error {
	_, err := ask(ctx, e, RemoveImage, func(context.Context) (none, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		found := e.imageOf(id)
		if found == nil {
			return none{}, fmt.Errorf("remove the image %s: %w", id, engine.ErrNotFound)
		}
		for _, o := range e.objects {
			if o.container != nil && o.container.image == found {
				return none{}, fmt.Errorf("remove the image %s, which the container %q uses: %w", id, o.Name, engine.ErrInUse)
			}
		}
		e.images = slices.DeleteFunc(e.images, func(one *picture) bool { return one == found })
		return none{}, nil
	})
	return err
}
