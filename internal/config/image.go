// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"errors"
	"strings"

	"github.com/distribution/reference"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// oneImage takes the name of an image that a registry gives. The digest is read apart,
// because the library takes those alone whose code the program happens to have. Its error
// has the name in it, and is not passed on.
func oneImage(text string) (string, error) {
	name, _, digested := strings.Cut(text, "@")
	named, err := reference.ParseNormalizedNamed(name)
	switch {
	case err != nil:
		return "", errors.New("it has to be the name of an image with its tag or its digest, as in ghcr.io/owner/name:1.0")
	case digested && !engine.Pinned(text):
		return "", errors.New("its digest has to be sha256: and 64 digits from 0 to f")
	case digested:
		return text, nil
	case strings.HasPrefix(name, "sha256:"): // which reads as a tag of an image that is called sha256
		return "", errors.New("it is the ID of an image on one machine, and no registry knows it: write its name with its tag or its digest")
	case reference.IsNameOnly(named):
		return "", errors.New("it has no tag and no digest, and whoever takes it for latest does not say so: write the one that it is")
	}
	return text, nil
}

// registryOf gives the host that has an image, in the one name by which logins are
// compared. It is asked of what oneImage took.
func registryOf(image string) string {
	name, _, _ := strings.Cut(image, "@")
	named, err := reference.ParseNormalizedNamed(name)
	if err != nil {
		return ""
	}
	return strings.ToLower(reference.Domain(named))
}
