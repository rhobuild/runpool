// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
	"strings"

	"github.com/distribution/reference"
)

// name is by what the images of a reference are asked for.
type name struct {
	reference string
	registry  string // the host, as a login has to name it
	digest    string // or empty when it is a tag, whose digest the registry says
}

// nameOf reads what a profile names, which the configuration took. What is no name of an image
// is asked of the engine as it is, whose error says so.
func nameOf(image string) name {
	n := name{reference: image}
	text, digest, _ := strings.Cut(image, "@")
	n.digest = digest
	if named, err := reference.ParseNormalizedNamed(text); err == nil {
		n.registry = reference.Domain(named)
	}
	return n
}

// RegistryOf gives the host of the registry of an image, or nothing when it is no name of one.
func RegistryOf(image string) string { return nameOf(image).registry }

// ofRelease is the name of the image that a release brings. Its reference is the repository
// alone, so the image of the release before serves until the one of this release passed.
func ofRelease(image string) name {
	n := nameOf(image)
	if n.digest != "" {
		n.reference = repositoryOf(image)
	}
	return n
}

// named is the image of a profile: the one that it names, or the one of the release.
func named(image, ofTheRelease string) name {
	if image == "" {
		return ofRelease(ofTheRelease)
	}
	return nameOf(image)
}

// ReferenceOf gives the reference that the rows of the image of a profile have.
func ReferenceOf(image, ofTheRelease string) string { return named(image, ofTheRelease).reference }

func repositoryOf(image string) string {
	text, _, _ := strings.Cut(image, "@")
	named, err := reference.ParseNormalizedNamed(text)
	if err != nil {
		return text
	}
	return reference.TrimNamed(named).String()
}

// name is by what the engine knows an image, whatever tags it has. When that name is removed
// and the image has another one, it stays.
func (id ID) name() string { return repositoryOf(id.Reference) + "@" + id.Digest }
