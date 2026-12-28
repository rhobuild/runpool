// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/regularfile"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// maxFile is the most that one file for the jobs has.
const maxFile = 1 << 20

// Content is a file for a job, as the job gets it.
type Content struct {
	Path string // where it goes in the job
	// Data is hidden from whatever prints it. No secret belongs there, since every job of
	// the profile can read it, and whoever wrote the file may not know that.
	Data    secret.Text
	Execute bool
}

// Files are what each job of a profile gets, in the order of their places, or why the
// profile takes no job.
type Files struct {
	Contents []Content
	// Err is document.Problems, with all that is wrong with the files of the profile. It
	// has the place in the configuration and not the name of the profile, which whoever
	// tells it adds: a line of everyProfile is told for each profile that it closes.
	Err error
}

// ReadFiles reads the files of every profile from the folder files, which is beside the
// configuration that path names, and gives them in the order of Profiles. A wrong one
// closes the profiles that have it and no other, and one with no files needs no folder.
//
// The folder may be a link to anywhere, as the configuration may. No name leaves it, by
// a link neither: one is followed when it is relative and stays inside, as those that
// Kubernetes makes there.
func (f *File) ReadFiles(path string) []Files {
	beside := filepath.Join(filepath.Dir(path), "files")
	// The separator asks the system for a folder, so nobody waits for a pipe there.
	root, err := os.OpenRoot(beside + string(filepath.Separator))
	if err == nil {
		defer root.Close()
	}
	all, taken := make([]Files, len(f.Profiles)), shelf{read: folder{beside, root}.read, files: map[string]file{}}
	for i, p := range f.Profiles {
		switch {
		case len(p.Files) == 0:
		case err != nil:
			all[i].Err = document.Problems{p.wrong(whyNoFolder(err, beside))}
		default:
			all[i] = taken.give(p)
		}
	}
	return all
}

// folder is the one of the files, open.
type folder struct {
	path string
	root *os.Root
}

// read reads a file of the folder and judges it.
func (f folder) read(name string) file {
	data, info, err := regularfile.Read(maxFile, f.root, name)
	switch {
	case err != nil:
		return file{wrong: f.whyNotTaken(err, name)}
	case len(data) > maxFile:
		return file{wrong: fmt.Sprintf("the file has more than %d MiB", maxFile>>20)}
	case hasPrivateKey(data):
		return file{wrong: "the file has a private key in it, and every job of the profile could read it: " +
			"give it to the jobs that need it as a secret of GitHub"}
	}
	return file{data: secret.Hide(string(data)), size: len(data), execute: info.Mode()&0o111 != 0}
}

// whyNoFolder says what keeps the folder files from being opened, and what to do.
func whyNoFolder(err error, folder string) string {
	what := bySystem(err).Error()
	switch {
	case errors.Is(err, fs.ErrNotExist) && isLink(os.Lstat, folder):
		what = "it is a link to one that is not here. Put the folder itself in its place, or mount the one that the link names too"
	case errors.Is(err, fs.ErrNotExist):
		return "there is no folder " + folder + ": make it, and put the files of the jobs in it"
	case errors.Is(err, fs.ErrPermission):
		what = whyClosed(folder, "")
	}
	return "the folder " + folder + " cannot be opened: " + what
}

// whyNotTaken says what keeps a file of the folder from being read, and what to do.
func (f folder) whyNotTaken(err error, name string) string {
	other, isOther := errors.AsType[*regularfile.NotRegular](err)
	switch {
	case isOther && other.Mode.IsDir():
		return "it is a folder, and each file in it needs a line of its own"
	case isOther:
		return "it is a pipe, a socket or a device, and a job gets regular files alone"
	case errors.Is(err, regularfile.ErrChanged):
		return "the file changed while it was read: start Runpool again once it is written"
	case errors.Is(err, leaves(f.root)):
		return "it leads out of the folder files, or it is a link with a whole path, and neither is followed: " +
			"put the file itself in the folder, or a relative link to one that is there"
	case errors.Is(err, fs.ErrNotExist) && isLink(f.root.Lstat, name):
		return "it is a link to a file that is not there: put the file itself in the folder files"
	case errors.Is(err, fs.ErrNotExist):
		return "there is no such file in the folder files"
	case errors.Is(err, fs.ErrPermission):
		return whyClosed(filepath.Join(f.path, name), f.path)
	}
	return "the file cannot be read: " + bySystem(err).Error()
}

// leaves is the error of an os.Root for a name that leaves it. The package os gives it
// no name of its own, so a root is asked for one.
func leaves(root *os.Root) error {
	_, err := root.Lstat("..")
	return bySystem(err)
}
