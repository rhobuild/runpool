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
	"time"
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

// atOnce asks that something ends with nobody writing to a pipe.
func atOnce(t *testing.T, does func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		does()
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second): // it is reached only when it never ends
		t.Fatal("it waits for ever")
	}
}

const (
	openTheFile   = "Runpool may not read it: on the machine, let everybody read it with chmod a+r. No secret belongs in it"
	openTheFolder = "Runpool may not pass through %s: on the machine, where it may have another path, give that folder to the group " +
		"of Runpool with chgrp %d, and let the group pass with chmod ug+x"
	noMode = "the system does not let Runpool read it, and no mode on the way says why: look for an access list, a link to a closed place, " +
		"or a security module such as SELinux"
)

func TestAConfigurationThatIsNoFileOrIsClosed(t *testing.T) {
	asks := func(t *testing.T, path, says string) {
		t.Helper()
		atOnce(t, func() {
			if _, err := Load(path, os.TempDir(), machine, nil); err == nil || err.Error() != path+": "+says {
				t.Errorf("it says\n%v\nand has to say\n%s: %s", err, path, says)
			}
		})
	}
	t.Run("a pipe", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		pipe(t, path)
		asks(t, path, "it is a pipe, a socket or a device, and the configuration has to be a regular file")
	})
	t.Run("a closed file", func(t *testing.T) {
		path := configured(t, smallest)
		closes(t, path)
		asks(t, path, openTheFile)
	})
	t.Run("a file in a closed folder", func(t *testing.T) {
		path := configured(t, smallest)
		closes(t, filepath.Dir(path))
		asks(t, path, fmt.Sprintf(openTheFolder, "the folder "+filepath.Dir(path), os.Getegid()))
	})
	t.Run("a link to a closed place", func(t *testing.T) {
		closed, path := configured(t, smallest), filepath.Join(t.TempDir(), "config.yaml")
		link(t, closed, path)
		closes(t, filepath.Dir(closed))
		asks(t, path, noMode)
	})
	// An access list or a security module says no where every mode says yes.
	if says := whyNotRead(os.ErrPermission, configured(t, smallest)); says != noMode {
		t.Errorf("of a file that no mode closes it says %q", says)
	}
}

func TestAJobGetsNothingThatIsNoFileOrIsClosed(t *testing.T) {
	path, f := ofFiles(t, "/opt/a: pipe", "/opt/b: below/a-pipe", "/opt/c: closed", "/opt/d: folder/a")
	pipe(t, inFolder(path, "pipe"))
	pipe(t, inFolder(path, "below"))
	writes(t, inFolder(path, "closed"), "")
	writes(t, inFolder(path, "folder/a"), "")
	closes(t, inFolder(path, "closed"))
	closes(t, inFolder(path, "folder"))
	atOnce(t, func() {
		refusesFiles(t, path, f, "it is a pipe, a socket or a device, and a job gets regular files alone", "the file cannot be read: not a directory",
			openTheFile, fmt.Sprintf(openTheFolder, "a folder on the way to it, below "+folderOf(path), os.Getegid()))
	})
}

func TestTheFolderIsNoPipeAndIsOpen(t *testing.T) {
	path, f := ofFiles(t, "/opt/a: a")
	says := path + ":5:5: profiles[0]: the folder " + folderOf(path) + " cannot be opened: "
	pipe(t, folderOf(path))
	atOnce(t, func() { isRefused(t, f.ReadFiles(path)[0], says+"not a directory") })

	path, f = ofFiles(t, "/opt/a: a")
	says = path + ":5:5: profiles[0]: the folder " + folderOf(path) + " cannot be opened: "
	writes(t, inFolder(path, "a"), "")
	closes(t, folderOf(path))
	isRefused(t, f.ReadFiles(path)[0], says+"Runpool may not read it: on the machine, let everybody read it and pass through it with chmod a+rx")

	if err := os.Chmod(folderOf(path), 0o600); err != nil { // it opens, and nobody passes through it
		t.Fatal(err)
	}
	refusesFiles(t, path, f, fmt.Sprintf(openTheFolder, "the folder "+folderOf(path), os.Getegid()))
}

// TestTheFilesAreClosedOnceTheyAreRead, by the number that the system gives to the next file
// that is opened, which is the lowest that is free.
func TestTheFilesAreClosedOnceTheyAreRead(t *testing.T) {
	next := func() uintptr {
		file, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		return file.Fd()
	}
	path, f := ofFiles(t, "/opt/a: a", "/opt/b: none")
	writes(t, inFolder(path, "a"), "")
	before := next()
	if f.ReadFiles(path); next() != before {
		t.Error("a file or a folder was left open")
	}
}
