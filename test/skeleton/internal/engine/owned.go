// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/moby/moby/client"
)

// Volume makes a volume that outlives the containers that use it. One that
// is there already is the same.
func (e *Engine) Volume(ctx context.Context, name string, labels map[string]string) error {
	_, err := e.client.VolumeCreate(ctx, client.VolumeCreateOptions{Name: name, Labels: labels})
	return err
}

// Owned lists by name what has a label: containers, networks and volumes.
func (e *Engine) Owned(ctx context.Context, label string) ([]string, error) {
	filter := make(client.Filters).Add("label", label)
	containers, err := e.client.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: filter})
	if err != nil {
		return nil, err
	}
	networks, err := e.client.NetworkList(ctx, client.NetworkListOptions{Filters: filter})
	if err != nil {
		return nil, err
	}
	volumes, err := e.client.VolumeList(ctx, client.VolumeListOptions{Filters: filter})
	if err != nil {
		return nil, err
	}
	var all []string
	for _, one := range containers.Items {
		all = append(all, "container "+one.ID)
	}
	for _, one := range networks.Items {
		all = append(all, "network "+one.Name)
	}
	for _, one := range volumes.Items {
		all = append(all, "volume "+one.Name)
	}
	return all, nil
}

// Remove takes away all that has a label: the containers first, with the
// volumes that are theirs alone, since they hold the rest.
func (e *Engine) Remove(ctx context.Context, label string) error {
	filter := make(client.Filters).Add("label", label)
	var failures []error
	failed := func(what string, err error) {
		if err != nil && !Gone(err) {
			failures = append(failures, fmt.Errorf("remove %s: %w", what, err))
		}
	}
	containers, err := e.client.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: filter})
	failed("the containers", err)
	for _, one := range containers.Items {
		_, err := e.client.ContainerRemove(ctx, one.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
		failed("the container "+one.ID, err)
	}
	networks, err := e.client.NetworkList(ctx, client.NetworkListOptions{Filters: filter})
	failed("the networks", err)
	for _, one := range networks.Items {
		_, err := e.client.NetworkRemove(ctx, one.ID, client.NetworkRemoveOptions{})
		failed("the network "+one.Name, err)
	}
	volumes, err := e.client.VolumeList(ctx, client.VolumeListOptions{Filters: filter})
	failed("the volumes", err)
	for _, one := range volumes.Items {
		_, err := e.client.VolumeRemove(ctx, one.Name, client.VolumeRemoveOptions{})
		failed("the volume "+one.Name, err)
	}
	return errors.Join(failures...)
}
