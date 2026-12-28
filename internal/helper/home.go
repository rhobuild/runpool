// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"cmp"
	"os"
	"path/filepath"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// homeOf is the home of the user for all that a job runs.
func homeOf(o protocol.Order, id identity) string {
	return cmp.Or(variable(o.AllVariables(), "HOME"), id.home)
}

// isIn says whether a folder is the home or lies in it. Neither path has a link.
func isIn(folder, home string) bool {
	return home != "" && strings.HasPrefix(folder+"/", home+"/")
}

// withoutLinks gives the folder that a path of the image leads to. From where nothing is
// there it goes on by name, since that may still be made. It gives none for the root,
// which is nobody's home, and for links that have no end.
func (p place) withoutLinks(path string) string {
	at, rest := p.root, strings.Split(path, "/")
	for links := 0; len(rest) > 0; {
		next := filepath.Join(at, rest[0])
		rest = rest[1:]
		to, err := os.Readlink(next)
		if err != nil { // It is no link, or it is not there.
			at = next
			continue
		}
		if links++; links > 40 { // Linux follows no more.
			return ""
		}
		if filepath.IsAbs(to) {
			at = "/"
		}
		rest = append(strings.Split(to, "/"), rest...)
	}
	if at == p.root {
		return ""
	}
	return at
}
