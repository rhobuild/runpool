// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

const (
	tooMany = "its files have more than 16 MiB, each counted at every place where it goes: put what is large in the image of its jobs"
	tooMuch = "with its files, those of the profiles have more than 64 MiB, each counted once: put what is large in the image of the jobs"
)

// having gives a profile these files, each at a place of its own.
func having(names ...string) (p Profile) {
	for i, name := range names {
		p.Files = append(p.Files, Placed{Path: fmt.Sprint("/opt/", i), Name: name})
	}
	return p
}

// many are the names of so many files of one profile.
func many(of string, files int) (names []string) {
	for i := range files {
		names = append(names, fmt.Sprint(of, i))
	}
	return names
}

// ofFull is a shelf whose folder has a file of 1 MiB by any name, with that name in it.
func ofFull() shelf {
	return shelf{files: map[string]file{}, read: func(name string) file {
		return file{data: secret.Hide(name), size: maxFile}
	}}
}

// TestTheFilesOfAProfileHaveALimit, which counts what is copied to a job. Whatever is
// beyond it is judged all the same, and all of it is told at once.
func TestTheFilesOfAProfileHaveALimit(t *testing.T) {
	var places []string
	for i := range 16 {
		places = append(places, fmt.Sprintf("/opt/%02d: most", i))
	}
	path, f := ofFiles(t, places...)
	writes(t, inFolder(path, "most"), strings.Repeat("0", 1<<20))
	if got := f.ReadFiles(path)[0]; got.Err != nil || len(got.Contents) != 16 {
		t.Errorf("16 files of 1 MiB give %d, %v", len(got.Contents), got.Err)
	}
	path, f = ofFiles(t, append(places, "/opt/b: one-more", "/opt/c: none")...)
	writes(t, inFolder(path, "most"), strings.Repeat("0", 1<<20))
	writes(t, inFolder(path, "one-more"), "0")
	isRefused(t, f.ReadFiles(path)[0], path+":5:5: profiles[0]: "+tooMany+"\n"+
		fmt.Sprintf("%s:%d:15: profiles[0].files.?: there is no such file in the folder files", path, firstLine+17))
}

// TestTheFilesOfAllHaveALimit, which counts once what Runpool holds, at however many places it
// goes. The profile that goes over it is closed, and takes no room from those that come after it.
func TestTheFilesOfAllHaveALimit(t *testing.T) {
	taken := ofFull()
	for i, one := range []struct {
		files []string
		says  string
	}{
		{many("a", 16), ""}, {many("b", 16), ""}, {many("c", 16), ""}, {many("d", 12), ""}, // 60 MiB
		{many("e", 17), tooMany + "\n" + tooMuch},
		{many("f", 5), tooMuch},
		{many("g", 3), ""},
		{append(many("a", 5), "g0", "last", "last", "last"), ""}, // all that is left
		{[]string{"one-more"}, tooMuch},
	} {
		got, says := taken.give(having(one.files...)), ""
		if got.Err != nil {
			says = strings.ReplaceAll(got.Err.Error(), ": ", "")
		}
		if says != strings.ReplaceAll(one.says, ": ", "") || one.says == "" && len(got.Contents) != len(one.files) {
			t.Errorf("profile %d has %d files, and is told %q; want %q", i, len(got.Contents), says, one.says)
		}
		for at, file := range got.Contents { // each is whole, though it is the last that has room
			if data := file.Data.Reveal(); data != one.files[at] {
				t.Errorf("profile %d has %q in the place of %q", i, data, one.files[at])
			}
		}
	}
}

// TestAFileIsWholeAfterARefusal: whoever is refused for the size of his files holds not all of
// them, and the next one that has the last of them gets it whole.
func TestAFileIsWholeAfterARefusal(t *testing.T) {
	taken := ofFull()
	if got := taken.give(having(many("a", 17)...)); got.Err == nil {
		t.Error("17 MiB are given to one profile")
	}
	gets(t, taken.give(having("a16")), [3]string{"/opt/0", "a16"})
}

// TestAFileIsJudgedAgain when it is read again: somebody may have written it meanwhile.
func TestAFileIsJudgedAgain(t *testing.T) {
	var read []string
	taken := shelf{files: map[string]file{}, read: func(name string) file {
		if name == "wrong" || slices.Contains(read, name) {
			return file{wrong: "it is another one"}
		}
		read = append(read, name)
		return file{data: secret.Hide(name), size: 1}
	}}
	for _, p := range []Profile{having("a", "wrong"), having("a")} {
		if got := taken.give(p); got.Err == nil || got.Contents != nil {
			t.Errorf("it has %d files, %v; want it refused", len(got.Contents), got.Err)
		}
	}
}
