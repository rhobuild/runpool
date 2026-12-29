// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// link is the address of a link of Markdown, after its text.
var link = regexp.MustCompile(`\]\(([^)\s]+)`)

// section gives what the changelog says of a version, which is the text of its release.
// The first heading has to be that version: another one says that the entry was not
// written, or that this is not the newest release.
func section(changelog, version, repository string) (string, error) {
	heading, text := "", ""
	for line := range strings.Lines(changelog) {
		if strings.HasPrefix(line, "## ") {
			if heading != "" {
				break
			}
			heading = strings.TrimSpace(line)
		} else if heading != "" {
			text += line
		}
	}
	if heading == "" {
		return "", errors.New("it has no heading of a version, as `## 2.0.0`")
	}
	if first := strings.Fields(heading + " -")[1]; strings.TrimPrefix(first, "v") != strings.TrimPrefix(version, "v") {
		return "", fmt.Errorf("its first heading is %q, and the release is %s. Land a change that puts the entry of %[2]s first, and release that commit", heading, version)
	}
	if text = strings.TrimSpace(text); text == "" {
		return "", fmt.Errorf("%q has no text under it", heading)
	}
	// The changelog is read beside the pages that it links to, and the page of a
	// release is not. So each link goes to the page as it was in that version.
	return link.ReplaceAllStringFunc(text, func(found string) string {
		to, err := url.Parse(strings.TrimPrefix(found, "]("))
		if err != nil || to.IsAbs() || to.Host != "" {
			return found
		}
		if to.Path == "" {
			to.Path = "CHANGELOG.md"
		}
		whole := url.URL{Scheme: "https", Host: "github.com", Path: path.Join("/", repository, "blob", version, path.Join("/", to.Path)), Fragment: to.Fragment}
		return "](" + whole.String()
	}), nil
}
