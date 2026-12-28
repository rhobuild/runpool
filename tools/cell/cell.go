// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package cell names the machines whose Docker Engine is chosen here and not by
// GitHub. The name of one is the name of its check, and what the engine there says
// of itself has to agree.
package cell

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Cell is one machine with its engine. Its words make its name, in this order.
type Cell struct {
	Engine       string `json:"engine"`       // the version of Docker Engine
	Store        string `json:"store"`        // where the engine keeps its images: containerd or overlay2
	Isolation    string `json:"isolation"`    // what the engine puts between a container and the machine: none or userns
	System       string `json:"system"`       // the version of Ubuntu
	Architecture string `json:"architecture"` // as Go names it
}

// All is each of these machines. The job `docker` of ci.yml has a leg for each, or the
// release ends without a proof of it. The job `capsules` of image.yml has one too, and
// nothing tells when it lacks one, so a change of this list is one of both matrices. The
// oldest engine is the floor of internal/engine/docker, and a test holds that.
var All = []Cell{
	{"29.10.2", "containerd", "none", "26.04", "amd64"},
	{"29.10.2", "containerd", "none", "26.04", "arm64"},
	{"29.10.2", "overlay2", "none", "24.04", "amd64"},
	{"29.10.2", "overlay2", "none", "24.04", "arm64"},
	{"29.10.1", "overlay2", "none", "24.04", "amd64"},
	{"29.10.1", "overlay2", "none", "24.04", "arm64"},
}

// InstallLimit is how long tools/cell/install may take to put an engine in its place.
// What a job calls after it comes on top of that.
const InstallLimit = 7 * time.Minute

// String is the name, such as 29.10.2-overlay2-none-24.04-amd64.
func (c Cell) String() string {
	return strings.Join([]string{c.Engine, c.Store, c.Isolation, c.System, c.Architecture}, "-")
}

// Parse gives the machine of All that has a name.
func Parse(name string) (Cell, error) {
	at := slices.IndexFunc(All, func(c Cell) bool { return c.String() == name })
	if at < 0 {
		return Cell{}, fmt.Errorf("no machine has the name %q, and these are the names: %v", name, All)
	}
	return All[at], nil
}

// Differences says, for each word of the name, in what another machine is not the
// one that is named. It is empty when they are the same.
func (c Cell) Differences(is Cell) (all []string) {
	for _, word := range []struct{ what, named, is string }{
		{"engine", c.Engine, is.Engine},
		{"image store", c.Store, is.Store},
		{"isolation", c.Isolation, is.Isolation},
		{"system", c.System, is.System},
		{"architecture", c.Architecture, is.Architecture},
	} {
		if word.is != word.named {
			all = append(all, fmt.Sprintf("the %s is %q, and the name says %q", word.what, word.is, word.named))
		}
	}
	return all
}
