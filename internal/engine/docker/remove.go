// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"fmt"

	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

func (e *Engine) Remove(ctx context.Context, o engine.Object) error {
	if o.Owner.Part == "" {
		return fmt.Errorf("remove the %s %q, which has no part: %w", o.Kind, o.Name, engine.ErrForeignResource)
	}
	found, err := e.object(ctx, o.Kind, o.ID)
	if err == nil && found.Owner != o.Owner {
		err = fmt.Errorf("its owner is %+v, and not %+v: %w", found.Owner, o.Owner, engine.ErrForeignResource)
	}
	if err == nil {
		err = ofObject(ctx, e.remove(ctx, found))
	}
	if err != nil && !errors.Is(err, engine.ErrNotFound) {
		return fmt.Errorf("remove the %s %q: %w", o.Kind, o.Name, err)
	}
	return nil
}

func (e *Engine) remove(ctx context.Context, o engine.Object) (err error) {
	switch o.Kind {
	case engine.KindContainer: // with the volumes that have no name, which go with it
		_, err = e.cli.ContainerRemove(ctx, o.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	case engine.KindNetwork:
		_, err = e.cli.NetworkRemove(ctx, o.ID, client.NetworkRemoveOptions{})
	case engine.KindVolume:
		_, err = e.cli.VolumeRemove(ctx, o.ID, client.VolumeRemoveOptions{})
	}
	return err
}

// MakeVolume reads the volume once it is there. Docker gives the one that has the
// name already, whoever made it, and once it has started again its answer leaves
// the labels of that one out.
func (e *Engine) MakeVolume(ctx context.Context, name string, o engine.Owner) error {
	if name == "" || !engine.OneInstance(o.Instance) || o.Part.Kind() != engine.KindVolume {
		return fmt.Errorf("make the volume %q for %+v: it needs a name, an instance and a part of volumes", name, o)
	}
	if _, err := e.cli.VolumeCreate(ctx, client.VolumeCreateOptions{Name: name, Labels: o.Labels()}); err != nil {
		return fmt.Errorf("make the volume %q: %w", name, ofDocker(ctx, err))
	}
	made, err := e.object(ctx, engine.KindVolume, name)
	if err == nil && made.Owner != o {
		err = fmt.Errorf("its owner is %+v: %w", made.Owner, engine.ErrForeignResource)
	}
	if err != nil {
		return fmt.Errorf("make the volume %q for %+v: %w", name, o, err)
	}
	return nil
}
