// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package cell

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Facts is what an engine says of itself and of its machine.
type Facts struct {
	Cell Cell `json:"machine"`
	// These are in no name. They are told for whoever looks for the reason of a
	// difference between two runs.
	Kernel     string `json:"kernel"`
	Containerd string `json:"containerd"`
	Runc       string `json:"runc"`
	Cgroups    string `json:"cgroups"`
}

// Read asks the engine that the docker command reaches. It takes the command as a
// function, which gets its arguments and gives what it wrote.
func Read(ctx context.Context, docker func(ctx context.Context, args ...string) ([]byte, error)) (Facts, error) {
	var version struct {
		Server struct {
			Version, Arch string
			Components    []struct{ Name, Version string }
		}
	}
	var info struct {
		Driver, OSVersion, KernelVersion, CgroupDriver, CgroupVersion string

		DriverStatus                  [][2]string
		SecurityOptions, ServerErrors []string
	}
	for _, one := range []struct {
		command string
		answer  any
	}{{"version", &version}, {"info", &info}} {
		text, err := docker(ctx, one.command, "--format", "{{json .}}")
		if err != nil {
			return Facts{}, err
		}
		if err := json.Unmarshal(text, one.answer); err != nil { //nolint:forbidigo // an answer has many fields more
			return Facts{}, fmt.Errorf("read what docker %s says: %w", one.command, err)
		}
	}
	// The command ends with 0 also when the engine answered with an error.
	if len(info.ServerErrors) > 0 {
		return Facts{}, fmt.Errorf("the engine does not say what it is: %s", strings.Join(info.ServerErrors, "; "))
	}
	facts := Facts{
		Cell:    Cell{Engine: version.Server.Version, System: info.OSVersion, Architecture: version.Server.Arch},
		Kernel:  info.KernelVersion,
		Cgroups: info.CgroupVersion + " by " + info.CgroupDriver,
	}
	for _, part := range version.Server.Components {
		switch part.Name {
		case "containerd":
			facts.Containerd = part.Version
		case "runc":
			facts.Runc = part.Version
		}
	}
	var noStore, noIsolation error
	facts.Cell.Store, noStore = store(info.Driver, info.DriverStatus)
	facts.Cell.Isolation, noIsolation = isolation(info.SecurityOptions)
	return facts, errors.Join(noStore, noIsolation)
}

// store reads where an engine keeps its images. With the store of containerd the
// driver has the name of a snapshotter, and its type says what it is.
func store(driver string, status [][2]string) (string, error) {
	switch {
	case driver == "overlay2":
		return "overlay2", nil
	case driver == "overlayfs" && slices.Contains(status, [2]string{"driver-type", "io.containerd.snapshotter.v1"}):
		return "containerd", nil
	}
	return "", fmt.Errorf("the engine keeps its images by %q, and no name has a word for that", driver)
}

// isolation reads the options of security of an engine. Each one is a name, with
// its values after a comma.
func isolation(options []string) (string, error) {
	found := "none"
	for _, option := range options {
		switch name, _, _ := strings.Cut(option, ","); name {
		case "name=userns":
			found = "userns"
		case "name=rootless":
			return "", errors.New("the engine does not run as root, and no name has a word for that")
		}
	}
	return found, nil
}
