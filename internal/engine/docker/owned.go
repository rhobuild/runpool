// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// labelled chooses what has the labels of an owner. With AnyInstance it is what
// has any instance.
func labelled(owner engine.Owner) client.Filters {
	chosen := make(client.Filters)
	for key, value := range owner.Labels() {
		if value == engine.AnyInstance {
			chosen.Add("label", key)
		} else {
			chosen.Add("label", key+"="+value)
		}
	}
	return chosen
}

func (e *Engine) Owned(ctx context.Context, of engine.Owner) (all []engine.Object, unread error) {
	if of.Instance == "" {
		return nil, errors.New("list what an instance has: nobody said which")
	}
	for _, one := range []struct {
		kind engine.ObjectKind
		list func(context.Context, client.Filters) ([]engine.Object, error)
	}{{engine.KindContainer, e.containers}, {engine.KindNetwork, e.networks}, {engine.KindVolume, e.volumes}} {
		if kind := of.Part.Kind(); kind != "" && kind != one.kind {
			continue
		}
		some, err := one.list(ctx, labelled(of))
		all = append(all, some...)
		if err != nil {
			unread = errors.Join(unread, fmt.Errorf("list the %ss of %s: %w", one.kind, of.Instance, err))
		}
		if err != nil && (ctx.Err() != nil || errors.Is(err, engine.ErrUnavailable)) { // as the next ones would
			break
		}
	}
	return slices.DeleteFunc(all, func(o engine.Object) bool { return o.Owner.Instance == "" }), unread
}

func (e *Engine) containers(ctx context.Context, chosen client.Filters) ([]engine.Object, error) {
	listed, err := e.cli.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: chosen})
	if err != nil {
		return nil, ofDocker(ctx, err)
	}
	return e.eachOf(ctx, listed.Items)
}

func (e *Engine) networks(ctx context.Context, chosen client.Filters) (all []engine.Object, err error) {
	listed, err := e.cli.NetworkList(ctx, client.NetworkListOptions{Filters: chosen})
	if err != nil {
		return nil, ofDocker(ctx, err)
	}
	for _, one := range listed.Items {
		all = append(all, networkObject(one.Network))
	}
	return all, nil
}

func (e *Engine) volumes(ctx context.Context, chosen client.Filters) (all []engine.Object, unread error) {
	listed, err := e.cli.VolumeList(ctx, client.VolumeListOptions{Filters: chosen})
	if err != nil {
		return nil, ofDocker(ctx, err)
	}
	for _, one := range listed.Items {
		read, err := volumeObject(one)
		if err == nil {
			all = append(all, read)
		}
		unread = errors.Join(unread, err)
	}
	return all, unread
}

// eachOf reads each container by itself, since the list of Docker says neither when
// one began nor how it ended. One that cannot be read hides none of the others.
func (e *Engine) eachOf(ctx context.Context, listed []container.Summary) (all []engine.Object, unread error) {
	for _, one := range listed {
		read, err := e.object(ctx, engine.KindContainer, one.ID)
		switch {
		case err == nil:
			all = append(all, read)
		case errors.Is(err, engine.ErrNotFound): // it went after the list was made
		case ctx.Err() != nil, errors.Is(err, engine.ErrUnavailable): // as the next ones would
			return all, errors.Join(unread, err)
		default:
			unread = errors.Join(unread, err)
		}
	}
	return all, unread
}

// object reads one object as it is now.
func (e *Engine) object(ctx context.Context, kind engine.ObjectKind, id string) (engine.Object, error) {
	failed := func(err error) (engine.Object, error) {
		return engine.Object{}, fmt.Errorf("the %s %s: %w", kind, id, ofDocker(ctx, err))
	}
	switch kind {
	case engine.KindContainer:
		found, err := e.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			return failed(err)
		}
		return containerObject(found.Container)
	case engine.KindNetwork:
		found, err := e.cli.NetworkInspect(ctx, id, client.NetworkInspectOptions{})
		if err != nil {
			return failed(err)
		}
		return networkObject(found.Network.Network), nil
	case engine.KindVolume:
		found, err := e.cli.VolumeInspect(ctx, id, client.VolumeInspectOptions{})
		if err != nil {
			return failed(err)
		}
		return volumeObject(found.Volume)
	default:
		return failed(errors.New("there is no such kind"))
	}
}

func containerObject(found container.InspectResponse) (engine.Object, error) {
	read := engine.Object{Kind: engine.KindContainer, ID: found.ID, Name: strings.TrimPrefix(found.Name, "/")}
	if found.Config != nil {
		read.Labels, read.Owner = found.Config.Labels, engine.OwnerOf(found.Config.Labels)
	}
	var made, state error
	read.Made, made = moment(found.Created)
	read.State, state = stateOf(found.State)
	if err := errors.Join(made, state); err != nil {
		return engine.Object{}, fmt.Errorf("the container %q: %w", read.Name, err)
	}
	return read, nil
}

func networkObject(found network.Network) engine.Object {
	return engine.Object{
		Kind: engine.KindNetwork, ID: found.ID, Name: found.Name,
		Owner: engine.OwnerOf(found.Labels), Labels: found.Labels, Range: rangeOf(found), Made: found.Created,
	}
}

func volumeObject(found volume.Volume) (engine.Object, error) {
	made, err := moment(found.CreatedAt)
	if err != nil {
		return engine.Object{}, fmt.Errorf("the volume %q: %w", found.Name, err)
	}
	return engine.Object{
		Kind: engine.KindVolume, ID: found.Name, Name: found.Name,
		Owner: engine.OwnerOf(found.Labels), Labels: found.Labels, Made: made,
	}, nil
}

func stateOf(found *container.State) (engine.State, error) {
	if found == nil {
		return engine.State{}, errors.New("docker says nothing of its state")
	}
	started, began := moment(found.StartedAt)
	ended, over := moment(found.FinishedAt)
	return engine.State{
		Running: found.Running, Code: found.ExitCode, OutOfMemory: found.OOMKilled, Started: started, Ended: ended,
	}, errors.Join(began, over)
}

// moment reads a time of Docker, which for what did not happen yet has none or the
// zero one.
func moment(text string) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, text)
}
