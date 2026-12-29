// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package image

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	spec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/rhobuild/runpool/v2/tools/build/iptables"
)

// source is where the code of the image is.
const source = "https://github.com/rhobuild/runpool"

// origin is what Go wrote into the programs of the image about their commit.
type origin struct {
	version, commit string
	time            time.Time // of the commit
}

// originOf reads every program of the image. All of them have to be of one commit.
func originOf(root string, architectures []string, read func(program string) (*debug.BuildInfo, error)) (origin, error) {
	var first origin
	for _, architecture := range architectures {
		for _, name := range Programs() {
			program := filepath.Join(Folder(root, architecture), name)
			info, err := read(program)
			if err != nil {
				return origin{}, err
			}
			one, err := stamp(info)
			if err != nil {
				return origin{}, fmt.Errorf("%s: %w", program, err)
			}
			if first == (origin{}) {
				first = one
			}
			if one != first {
				return origin{}, fmt.Errorf("%s is %s, and another program of the image is %s", program, one.version, first.version)
			}
		}
	}
	return first, nil
}

// stamp gives what Go wrote into one program.
func stamp(info *debug.BuildInfo) (origin, error) {
	one := origin{version: info.Main.Version}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			one.commit = setting.Value
		case "GOEXPERIMENT": // `go env -w` gives it to each build, and no variable takes it back
			return origin{}, fmt.Errorf("it was compiled with GOEXPERIMENT=%s, which this computer sets", setting.Value)
		case "vcs.time":
			var err error
			if one.time, err = time.Parse(time.RFC3339, setting.Value); err != nil {
				return origin{}, err
			}
		}
	}
	if one.version == "" || one.commit == "" || one.time.IsZero() {
		return origin{}, errors.New("it does not say its commit, since it was compiled outside a clone")
	}
	return one, nil
}

// words are what the image says of itself.
func (o origin) words(under base) words {
	return words{
		spec.AnnotationSource:          source,
		spec.AnnotationRevision:        o.commit,
		spec.AnnotationVersion:         o.version,
		spec.AnnotationCreated:         o.time.UTC().Format(time.RFC3339),
		spec.AnnotationLicenses:        licences(),
		spec.AnnotationBaseImageName:   under.name,
		spec.AnnotationBaseImageDigest: under.digest,
	}
}

// licences is the expression of all that the image has inside: Runpool and the modules
// of Go that it links, the packages of the base, the support code of GCC, and what
// iptables is built from.
func licences() string {
	all := []string{
		"Apache-2.0", "BSD-3-Clause", "MIT",
		"GPL-2.0-only", "GPL-2.0-or-later", "MPL-2.0",
		"GPL-3.0-or-later WITH GCC-exception-3.1",
	}
	for _, one := range iptables.Sources() {
		all = append(all, one.Licence)
	}
	slices.Sort(all)
	return strings.Join(slices.Compact(all), " AND ")
}
