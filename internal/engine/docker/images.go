// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/distribution/reference"
	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/versions"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

func (e *Engine) Digest(ctx context.Context, tag string, login *engine.Login) (string, error) {
	named, err := reference.ParseNormalizedNamed(tag)
	if err != nil {
		return "", fmt.Errorf("the image %q: %w", tag, err)
	}
	sent, err := loginFor(named, login)
	if err != nil {
		return "", err
	}
	name := reference.TagNameOnly(named).String()
	found, err := e.cli.DistributionInspect(ctx, name, client.DistributionInspectOptions{EncodedRegistryAuth: sent})
	if err != nil {
		return "", fmt.Errorf("ask the registry for %s: %w", name, ofRegistry(ctx, err, login))
	}
	return found.Descriptor.Digest.String(), nil
}

func (e *Engine) Image(ctx context.Context, name string) (engine.Image, error) {
	return e.imageBy(ctx, name, name)
}

// imageBy reads an image, whose digest is the one of the name that it is known by.
func (e *Engine) imageBy(ctx context.Context, id, name string) (engine.Image, error) {
	asked, err := e.cli.ImageInspect(ctx, id)
	if err != nil {
		return engine.Image{}, fmt.Errorf("the image %q: %w", id, ofDocker(ctx, err))
	}
	found := asked.InspectResponse
	// The store of containerd has the name by which an image was pulled among its
	// tags, also when that is a digest.
	tags := slices.DeleteFunc(found.RepoTags, func(name string) bool { return strings.Contains(name, "@") })
	read := engine.Image{
		ID: found.ID, Digest: e.digestOf(name, found), Names: tags, Architecture: found.Architecture, Size: found.Size,
	}
	if c := found.Config; c != nil {
		read.User, read.Folder, read.Variables, read.Labels = c.User, c.WorkingDir, c.Env, c.Labels
	}
	return read, nil
}

// digestOf takes the digest that goes with a name. An image that came by other
// names, or from two registries, has more of them. One repository may have given
// the same image by two, and then this is the first: the older store does not say
// which of them a tag has, and only a name with its digest asks for one.
func (e *Engine) digestOf(name string, found image.InspectResponse) (digest string) {
	// The store of containerd, which alone gives a descriptor, writes a digest for
	// each name: also for what was built or loaded here, and none for an image whose
	// last name went to a later one. Since version 1.53 the API says what a registry
	// gave, and there the descriptor has the digest by which it did.
	if found.Descriptor != nil && versions.GreaterThanOrEqualTo(e.cli.ClientVersion(), "1.53") {
		if found.Identity == nil || len(found.Identity.Pull) == 0 {
			return ""
		}
		return found.Descriptor.Digest.String()
	}
	repository := ""
	if named, err := reference.ParseNormalizedNamed(name); err == nil {
		if pinned, ok := named.(reference.Digested); ok {
			return pinned.Digest().String()
		}
		repository = reference.FamiliarName(named)
	}
	for _, one := range found.RepoDigests {
		of, its, _ := strings.Cut(one, "@")
		if of == repository {
			return its
		}
		digest = cmp.Or(digest, its)
	}
	return digest
}

// Pull reads the image again when Docker says that the pull ended. An image of one
// architecture is brought whatever was asked for, with no more than a warning.
func (e *Engine) Pull(ctx context.Context, name, architecture string, login *engine.Login) (engine.Image, error) {
	named, err := reference.ParseNormalizedNamed(name)
	if err != nil {
		return engine.Image{}, fmt.Errorf("pull %q: %w", name, err)
	}
	digested, ok := named.(reference.Digested)
	if !ok {
		return engine.Image{}, fmt.Errorf("pull %q: a tag may have other bytes tomorrow, and only a digest serves", name)
	}
	sent, err := loginFor(named, login)
	if err != nil {
		return engine.Image{}, err
	}
	pinned := reference.TrimNamed(named).String() + "@" + digested.Digest().String()
	options := client.ImagePullOptions{RegistryAuth: sent, Platforms: []ocispec.Platform{{OS: "linux", Architecture: architecture}}}
	if err := pull(ctx, e.cli, pinned, options); err != nil {
		return engine.Image{}, fmt.Errorf("pull %s: %w", pinned, ofRegistry(ctx, err, login))
	}
	brought, err := e.Image(ctx, pinned)
	if err != nil {
		return engine.Image{}, fmt.Errorf("after its pull: %w", err)
	}
	if brought.Architecture != architecture {
		return engine.Image{}, fmt.Errorf("pull %s: %w: it is for %s, and this machine wants %s", pinned, engine.ErrOtherArchitecture, brought.Architecture, architecture)
	}
	return brought, nil
}

// loginFor writes a login as Docker takes it. Docker hands what it is given to
// whatever registry an image is of, so the two are compared here: only a pull to
// the store of containerd compares them too. For an image of its own registry
// Docker hands it also to a mirror that the owner of the machine set.
func loginFor(named reference.Named, login *engine.Login) (string, error) {
	if login == nil {
		return "", nil
	}
	if of := reference.Domain(named); login.Registry != of {
		return "", fmt.Errorf("the image %s is of the registry %s, and the login is of %s", named, of, login.Registry)
	}
	return authconfig.Encode(registry.AuthConfig{
		Username: login.User.Reveal(), Password: login.Password.Reveal(), ServerAddress: login.Registry,
	})
}

// Images reads each image by itself, since the list of Docker says neither the
// architecture of one nor what it names for its program.
func (e *Engine) Images(ctx context.Context) ([]engine.Image, error) {
	listed, err := e.cli.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list the images: %w", ofDocker(ctx, err))
	}
	var all []engine.Image
	for _, one := range listed.Items {
		read, err := e.Image(ctx, one.ID)
		if errors.Is(err, engine.ErrNotFound) {
			continue // it went after the list was made
		}
		if err != nil {
			return nil, err
		}
		all = append(all, read)
	}
	return all, nil
}

func (e *Engine) RemoveImage(ctx context.Context, id string) error {
	_, err := e.cli.ImageRemove(ctx, id, client.ImageRemoveOptions{})
	if err = ofObject(ctx, err); cerrdefs.IsConflict(err) {
		err = fmt.Errorf("%w: %w", engine.ErrInUse, err)
	}
	if err != nil {
		return fmt.Errorf("remove the image %s: %w", id, err)
	}
	return nil
}
