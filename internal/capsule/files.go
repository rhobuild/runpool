// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"archive/tar"
	"fmt"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// File is one that a job finds in its place. It says no more of its rights than whether it
// runs: whose it is and who reads it depend on the home of the user, which the image alone
// knows, so the helper gives them.
type File struct {
	Path    string // where it goes in the job, whole
	Content secret.Text
	Execute bool
}

// source is where a file lies in the capsule until the helper puts it in its place. A number
// names it, since its own path may be as long as Linux takes one.
func source(i int) string { return fmt.Sprintf("%s/%d", protocol.FilesFolder, i) }

// orders tells the helper of each file, and nothing of what is in it.
func orders(files []File) []protocol.File {
	var all []protocol.File
	for i, one := range files {
		all = append(all, protocol.File{From: source(i), To: one.Path, Execute: one.Execute})
	}
	return all
}

// putFiles writes each file where its order says that it lies. The tar cannot put it in its
// place: it would go through the links of the image, and the image alone knows its owner.
func putFiles(archive *tar.Writer, files []File) error {
	if err := folder(archive, protocol.FilesFolder); err != nil {
		return err
	}
	for i, one := range files {
		content := one.Content.Reveal()
		if err := put(archive, &tar.Header{Typeflag: tar.TypeReg, Name: source(i), Mode: 0o600, Size: int64(len(content))}, strings.NewReader(content)); err != nil {
			return err
		}
	}
	return nil
}
