// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// labelController is on the container of the controller and on no other.
const labelController = "io.runpool.controller"

// ownFiles are what Docker mounts in each container from the folder that it keeps
// for that container.
var ownFiles = []string{"/etc/hostname", "/etc/hosts", "/etc/resolv.conf"}

// containerFile is one of them where Docker keeps it. The folder of the containers
// may be a disk of its own, whose files the kernel names from there on, or a link
// to another place.
var containerFile = regexp.MustCompile(`(?:containers|^)/([0-9a-f]{64})/(?:hostname|hosts|resolv\.conf)`)

// Self finds the container by what is mounted in it, since its name and its host
// name are for whoever starts it to choose. One on the network of another container
// has the three files of that other one, so it is not found.
func (e *Engine) Self(ctx context.Context) (engine.Self, error) {
	mounts, err := os.ReadFile(e.mounts)
	if err != nil {
		return engine.Self{}, fmt.Errorf("read what is mounted for this program: %w", err)
	}
	id, err := containerOf(string(mounts))
	if err != nil {
		return engine.Self{}, err
	}
	asked, err := e.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return engine.Self{}, fmt.Errorf("ask Docker for the container %s, which the mounts of this program name: %w", id, ofDocker(ctx, err))
	}
	found := asked.Container
	if found.Config == nil || found.Config.Labels[labelController] != "true" {
		return engine.Self{}, fmt.Errorf("the container %s has no label %s=true: give it the label when it is that of this program. When it is another one, this program is on its network, and has to be on that of the machine", id, labelController)
	}
	// By its ID, since the name that it was started by may have gone to a later one.
	image, err := e.imageBy(ctx, found.Image, found.Config.Image)
	if err != nil {
		return engine.Self{}, fmt.Errorf("the container %s: %w", id, err)
	}
	self := engine.Self{Container: id, Image: image, Folders: map[string]string{}}
	if found.HostConfig != nil {
		// A Docker that was killed takes one with unless-stopped for one that somebody
		// stopped, and leaves it so.
		self.Returns = found.HostConfig.RestartPolicy.Name == container.RestartPolicyAlways
		self.OnMachine = found.HostConfig.NetworkMode.IsHost()
	}
	for _, one := range found.Mounts {
		if one.Source != "" { // a folder in memory has none
			self.Folders[one.Destination] = one.Source
		}
	}
	return self, nil
}

// containerOf reads which container a program runs in, from a text like
// /proc/self/mountinfo. There the field before the place of a mount is what is
// mounted. An operator may mount a file of his own over one of the three, and
// those that are left have to name one container.
func containerOf(mounts string) (id string, err error) {
	for line := range strings.Lines(mounts) {
		fields := strings.Fields(line)
		if len(fields) < 5 || !slices.Contains(ownFiles, fields[4]) {
			continue
		}
		found := containerFile.FindStringSubmatch(fields[3])
		if found == nil {
			continue
		}
		if id != "" && id != found[1] {
			return "", fmt.Errorf("the mounts of this program name two containers, %s and %s", id, found[1])
		}
		id = found[1]
	}
	if id == "" {
		return "", fmt.Errorf("this program is in no container of Docker: no mount of %s names one", strings.Join(ownFiles, ", "))
	}
	return id, nil
}
