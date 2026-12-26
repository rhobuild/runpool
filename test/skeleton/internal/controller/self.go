// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/engine"
)

// ownFiles are what Docker mounts into every container from the folder of
// that container.
var ownFiles = []string{"/etc/hostname", "/etc/hosts", "/etc/resolv.conf"}

var containerFolder = regexp.MustCompile(`/containers/([0-9a-f]{64})/`)

// ownID reads in a text like /proc/self/mountinfo the ID of the container
// that reads it. The field before the place of a mount is what is mounted
// there. All the files must name the same container.
func ownID(mounts string) (string, error) {
	id := ""
	for line := range strings.Lines(mounts) {
		fields := strings.Fields(line)
		if len(fields) < 5 || !slices.Contains(ownFiles, fields[4]) {
			continue
		}
		found := containerFolder.FindStringSubmatch(fields[3])
		if found == nil {
			continue // Somebody mounted a file of his own over it.
		}
		if id != "" && id != found[1] {
			return "", fmt.Errorf("the mounts name two containers, %s and %s", id, found[1])
		}
		id = found[1]
	}
	if id == "" {
		return "", fmt.Errorf("no mount of %v names a container", ownFiles)
	}
	return id, nil
}

// self finds the container that this program runs in. Its image is what the
// gateways start from.
func self(ctx context.Context, e containers) (engine.Container, error) {
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return engine.Container{}, err
	}
	id, err := ownID(string(mounts))
	if err != nil {
		return engine.Container{}, err
	}
	found, err := e.Container(ctx, id)
	if err != nil {
		return engine.Container{}, fmt.Errorf("our own container %s: %w", id, err)
	}
	name, value, _ := strings.Cut(Own, "=")
	if found.Labels[name] != value {
		return engine.Container{}, fmt.Errorf("the container %s has no label %s, so it is not ours", id, Own)
	}
	return found, nil
}
