// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/regularfile"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// ofFiles writes the configuration of two profiles, one of which has these files, and gives
// its path and what it says. The line of the first file is firstLine.
func ofFiles(t *testing.T, files ...string) (string, *File) {
	t.Helper()
	text := with(t, "    memory: 6GiB\n", "    memory: 6GiB\n    files:\n      "+strings.Join(files, "\n      ")+"\n  - {name: none, cpu: 1, memory: 1GiB}\n")
	return loaded(t, edited(t, text, "profiles: [runpool-standard]", "profiles: [runpool-standard, none]"))
}

const firstLine = 9

// loaded puts a configuration in a new folder, and gives its path and what it says.
func loaded(t *testing.T, text string) (string, *File) {
	t.Helper()
	path := configured(t, text)
	f, err := Load(path, t.TempDir(), machine, nil)
	if err != nil {
		t.Fatal(err)
	}
	return path, f
}

func folderOf(path string) string       { return filepath.Join(filepath.Dir(path), "files") }
func inFolder(path, name string) string { return filepath.Join(folderOf(path), name) }

// gets asks that a profile has these files, which come as place, content and a mark for one
// that is a program.
func gets(t *testing.T, got Files, want ...[3]string) {
	t.Helper()
	if got.Err != nil || len(got.Contents) != len(want) {
		t.Fatalf("it has %d files, %v; want %d", len(got.Contents), got.Err, len(want))
	}
	for i, one := range got.Contents {
		if one.Path != want[i][0] || !one.Data.Equal(secret.Hide(want[i][1])) || one.Execute != (want[i][2] != "") {
			t.Errorf("file %d goes to %s, a program: %v; want %s, %q, with its text", i, one.Path, one.Execute, want[i][0], want[i][2])
		}
	}
}

func TestAJobGetsItsFiles(t *testing.T) {
	const any, program = "a text\x00\xff that is\r\nnot of UTF-8\n", "#!/bin/sh\n"
	path, f := ofFiles(t, "/opt/z: of-the-group", "/opt/y: of-its-owner", "/opt/x: of-others", "/etc/empty: empty", "/opt/a: of/a/team/settings.xml", "/opt/b: of/a/team/settings.xml")
	writes(t, inFolder(path, "empty"), "")
	writes(t, inFolder(path, "of/a/team/settings.xml"), any)
	for name, mode := range map[string]fs.FileMode{"of-the-group": 0o610, "of-its-owner": 0o700, "of-others": 0o601} {
		writes(t, inFolder(path, name), program)
		if err := os.Chmod(inFolder(path, name), mode); err != nil {
			t.Fatal(err)
		}
	}
	mark := "a program"
	if runtime.GOOS == "windows" { // no file is one there by its mode
		mark = ""
	}
	for range 2 { // a second reading gives the same
		all := f.ReadFiles(path)
		gets(t, all[0], [3]string{"/etc/empty"}, [3]string{"/opt/a", any}, [3]string{"/opt/b", any},
			[3]string{"/opt/x", program, mark}, [3]string{"/opt/y", program, mark}, [3]string{"/opt/z", program, mark})
		gets(t, all[1])
		if says := fmt.Sprintf("%v %+v %#v", all, all, all); strings.Contains(says, "a text") {
			t.Errorf("what prints the files shows what is in them: %s", says)
		}
	}
}

// TestTheFolderIsBesideTheConfiguration, by the path that names it: Kubernetes mounts the
// file as a link to another folder.
func TestTheFolderIsBesideTheConfiguration(t *testing.T) {
	elsewhere, f := ofFiles(t, "/opt/a: a")
	writes(t, inFolder(elsewhere, "a"), "beside the file")
	path := filepath.Join(t.TempDir(), "config.yaml")
	link(t, elsewhere, path)
	writes(t, inFolder(path, "a"), "beside the link")
	gets(t, f.ReadFiles(path)[0], [3]string{"/opt/a", "beside the link"})
}

// TestALinkStaysInTheFolder: Kubernetes makes the folder of links that lead to each other,
// and one that leads out would give the jobs a file of the machine.
func TestALinkStaysInTheFolder(t *testing.T) {
	path, f := ofFiles(t, "/opt/a: a")
	writes(t, inFolder(path, "..2026/a"), "inside")
	link(t, "..2026", inFolder(path, "..data"))
	link(t, filepath.Join("..data", "a"), inFolder(path, "a"))
	gets(t, f.ReadFiles(path)[0], [3]string{"/opt/a", "inside"})

	other := filepath.Join(t.TempDir(), "config.yaml")
	link(t, folderOf(path), folderOf(other)) // whoever starts Runpool names the folder itself
	gets(t, f.ReadFiles(other)[0], [3]string{"/opt/a", "inside"})

	const out = "it leads out of the folder files, or it is a link with a whole path, and neither is followed: " +
		"put the file itself in the folder, or a relative link to one that is there"
	path, f = ofFiles(t, "/opt/a: by-its-name", "/opt/b: whole", "/opt/c: of/another", "/opt/d: whole-and-inside", "/opt/e: gone")
	writes(t, filepath.Join(filepath.Dir(path), "outside"), "outside")
	writes(t, inFolder(path, "inside"), "inside")
	link(t, filepath.Join("..", "outside"), inFolder(path, "by-its-name"))
	link(t, filepath.Join(filepath.Dir(path), "outside"), inFolder(path, "whole"))
	link(t, inFolder(path, "inside"), inFolder(path, "whole-and-inside"))
	link(t, "..", inFolder(path, "of"))
	link(t, "none", inFolder(path, "gone"))
	refusesFiles(t, path, f, out, out, out, out, "it is a link to a file that is not there: put the file itself in the folder files")
}

// refusesFiles asks for the whole text of the refusal of the first profile, which has a line
// for each file, in the order of the configuration, and nothing of a file. The other
// profile has none, and is never closed.
func refusesFiles(t *testing.T, path string, f *File, what ...string) {
	t.Helper()
	var want []string
	places := slices.SortedFunc(slices.Values(f.Profiles[0].Files), func(a, b Placed) int { return a.Place.Line - b.Place.Line })
	for i, one := range places {
		if what[i] != "" {
			want = append(want, fmt.Sprintf("%s:%d:%d: profiles[0].files.?: %s", path, firstLine+i, one.Place.Column, what[i]))
		}
	}
	all := f.ReadFiles(path)
	isRefused(t, all[0], strings.Join(want, "\n"))
	gets(t, all[1])
}

// isRefused asks that a profile has no file, and for the whole text of why.
func isRefused(t *testing.T, got Files, says string) {
	t.Helper()
	if got.Contents != nil || got.Err == nil {
		t.Fatalf("it has %d files, %v; want it refused with\n%s", len(got.Contents), got.Err, says)
	}
	if got.Err.Error() != says {
		t.Errorf("it says\n%v\nand has to say\n%s", got.Err, says)
	}
}

const key = "the file has a private key in it, and every job of the profile could read it: give it to the jobs that need it as a secret of GitHub"

// TestAllThatMayNotEnterAJobIsToldAtOnce, by its line in the configuration.
func TestAllThatMayNotEnterAJobIsToldAtOnce(t *testing.T) {
	path, f := ofFiles(t, "/opt/z: absent", "/opt/y: folder", "/opt/x: good", "/opt/w: large", "/opt/v: key", "/opt/u: file/below")
	writes(t, inFolder(path, "folder/a"), "")
	writes(t, inFolder(path, "good"), "good")
	writes(t, inFolder(path, "large"), strings.Repeat("a", 1<<20+1))
	writes(t, inFolder(path, "key"), "-----BEGIN PRIVATE KEY-----\n")
	refusesFiles(t, path, f, "there is no such file in the folder files", "it is a folder, and each file in it needs a line of its own",
		"", "the file has more than 1 MiB", key, "there is no such file in the folder files")
}

// TestTheFolderHasToBeThere, and one refusal at the line of the profile says so.
func TestTheFolderHasToBeThere(t *testing.T) {
	path, f := ofFiles(t, "/opt/a: a", "/opt/b: b")
	folder := folderOf(path)
	isRefused(t, f.ReadFiles(path)[0], path+":5:5: profiles[0]: there is no folder "+folder+": make it, and put the files of the jobs in it")
	writes(t, folder, "")
	got := f.ReadFiles(path)
	if err := got[0].Err; err == nil || strings.Count(err.Error(), folder) != 1 { // each system has its own words for it
		t.Errorf("a file in the place of the folder gives %v", err)
	}
	gets(t, got[1])

	path, f = ofFiles(t, "/opt/a: a")
	folder = folderOf(path)
	link(t, "none", folder)
	isRefused(t, f.ReadFiles(path)[0], path+":5:5: profiles[0]: the folder "+folder+" cannot be opened: it is a link to one that is not here. "+
		"Put the folder itself in its place, or mount the one that the link names too")
}

// TestAWrongFileClosesWhoeverHasIt: one of every profile closes each, but for one that has
// another file in its place.
func TestAWrongFileClosesWhoeverHasIt(t *testing.T) {
	path, f := loaded(t, changed(t, "memory: 4GiB}", "memory: 4GiB, files: {/opt/a: right}}")+"everyProfile: {files: {/opt/a: wrong}}\n")
	writes(t, inFolder(path, "right"), "right")
	all := f.ReadFiles(path)
	isRefused(t, all[0], f.EveryProfile.Files[0].Place.String()+": everyProfile.files.?: there is no such file in the folder files")
	gets(t, all[1], [3]string{"/opt/a", "right"})
}

func TestWhyAFileIsNotTaken(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for err, want := range map[error]string{
		regularfile.ErrChanged: "the file changed while it was read: start Runpool again once it is written",
		&fs.PathError{Op: "read", Path: "a-name", Err: errors.New("input/output error")}: "the file cannot be read: input/output error",
	} {
		if got := (folder{"any", root}).whyNotTaken(err, "a-name"); got != want {
			t.Errorf("of %v it says %q; want %q", err, got, want)
		}
	}
}
