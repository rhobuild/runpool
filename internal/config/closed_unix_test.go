// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// closes takes every permission away from a path until the test ends.
func closes(t *testing.T, path string) {
	t.Helper()
	was, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(path, was.Mode()); err != nil { // or nobody removes it
			t.Error(err)
		}
	})
	if file, err := os.Open(path); err == nil {
		t.Skip("this user opens a file of any mode", file.Close())
	}
}

func pipe(t *testing.T, path string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), syscall.Mkfifo(path, 0o600)); err != nil {
		t.Fatal(err)
	}
}

const (
	openTheFile   = "Runpool may not read it: on the machine, let everybody read it with chmod a+r. No secret belongs in it"
	openTheFolder = "Runpool may not pass through %s: on the machine, where it may have another path, give that folder to the group " +
		"of Runpool with chgrp %d, and let the group pass with chmod ug+x"
	noMode = "the system does not let Runpool read it, and no mode on the way says why: look for an access list, a link to a closed place, " +
		"or a security module such as SELinux"
)

// TestAConfigurationThatIsClosed says what to open, and one that is a pipe keeps nobody waiting.
func TestAConfigurationThatIsClosed(t *testing.T) {
	asPipe := filepath.Join(t.TempDir(), "config.yaml")
	pipe(t, asPipe)
	file, below, far, linked := configured(t, smallest), configured(t, smallest), configured(t, smallest), filepath.Join(t.TempDir(), "config.yaml")
	link(t, far, linked)
	closes(t, file)
	closes(t, filepath.Dir(below))
	closes(t, filepath.Dir(far))
	for path, want := range map[string]string{
		asPipe: "it is a pipe, a socket or a device, and the configuration has to be a regular file",
		file:   openTheFile,
		below:  fmt.Sprintf(openTheFolder, "the folder "+filepath.Dir(below), os.Getegid()),
		linked: noMode,
	} {
		if says := stops(t, path, os.TempDir()); says != path+": "+want {
			t.Errorf("it says\n%s\nand has to say\n%s", says, want)
		}
	}
}

// TestAJobGetsNothingThatIsClosed, nor what is no file, and nobody waits for a pipe.
func TestAJobGetsNothingThatIsClosed(t *testing.T) {
	path, f := ofFiles(t, "/opt/a: pipe", "/opt/b: closed", "/opt/c: folder/a")
	pipe(t, inFolder(path, "pipe"))
	writes(t, inFolder(path, "closed"), "")
	writes(t, inFolder(path, "folder/a"), "")
	closes(t, inFolder(path, "closed"))
	closes(t, inFolder(path, "folder"))
	refusesFiles(t, path, f, "it is a pipe, a socket or a device, and a job gets regular files alone", openTheFile,
		fmt.Sprintf(openTheFolder, "a folder on the way to it, below "+folderOf(path), os.Getegid()))
}

func TestTheFolderIsNoPipeAndIsOpen(t *testing.T) {
	refused := func(path string, f *File, why string) {
		t.Helper()
		isRefused(t, f.ReadFiles(path)[0], path+":5:5: profiles[0]: the folder "+folderOf(path)+" cannot be opened: "+why)
	}
	path, f := ofFiles(t, "/opt/a: a")
	pipe(t, folderOf(path))
	refused(path, f, "not a directory")
	path, f = ofFiles(t, "/opt/a: a")
	writes(t, inFolder(path, "a"), "")
	closes(t, folderOf(path))
	refused(path, f, "Runpool may not read it: on the machine, let everybody read it and pass through it with chmod a+rx")
}
