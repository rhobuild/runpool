// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

const (
	tooMany = "its files have more than 16 MiB, each counted at every place where it goes: put what is large in the image of its jobs"
	tooMuch = "with its files, those of the profiles have more than 64 MiB, each counted once: put what is large in the image of the jobs"
)

// sized makes a file of the folder, or changes it, to one with this many bytes. None has a
// letter, so it takes no room on the disk and little time to be judged.
func sized(t *testing.T, path, name string, bytes int64) {
	t.Helper()
	writes(t, inFolder(path, name), "")
	if err := os.Truncate(inFolder(path, name), bytes); err != nil {
		t.Fatal(err)
	}
}

// times gives a line for each of so many places, all of them of one name or, when the name
// has a verb, each of its own.
func times(of string, places int, name string) []string {
	var all []string
	for i := range places {
		if strings.Contains(name, "%") {
			all = append(all, fmt.Sprintf("/opt/%s/%02d: "+name, of, i, i))
		} else {
			all = append(all, fmt.Sprintf("/opt/%s/%02d: %s", of, i, name))
		}
	}
	return all
}

// TestTheFilesOfAProfileHaveALimit, which counts what is copied to a job. Whatever is
// beyond it is judged all the same, and all of it is told at once.
func TestTheFilesOfAProfileHaveALimit(t *testing.T) {
	path, f := ofFiles(t, times("a", 16, "most")...)
	sized(t, path, "most", 1<<20)
	if got := f.ReadFiles(path)[0]; got.Err != nil || len(got.Contents) != 16 {
		t.Errorf("16 files of 1 MiB give %d, %v", len(got.Contents), got.Err)
	}
	path, f = ofFiles(t, append(times("a", 16, "most"), "/opt/b: one-more", "/opt/c: none", "/opt/d: key", "/opt/e: most")...)
	sized(t, path, "most", 1<<20)
	sized(t, path, "one-more", 1)
	writes(t, inFolder(path, "key"), "-----BEGIN PRIVATE KEY-----\n")
	isRefused(t, f.ReadFiles(path)[0], strings.Join([]string{
		path + ":5:5: profiles[0]: " + tooMany,
		fmt.Sprintf("%s:%d:15: profiles[0].files.?: there is no such file in the folder files", path, firstLine+17),
		fmt.Sprintf("%s:%d:15: profiles[0].files.?: %s", path, firstLine+18, key),
	}, "\n"))
}

// ofMany writes a configuration in which each profile has these files of its own, and every
// one has those of everyProfile.
func ofMany(t *testing.T, every []string, own ...[]string) (string, *File) {
	t.Helper()
	var profiles, names []string
	for i, files := range own {
		names = append(names, fmt.Sprintf("p%d", i))
		profiles = append(profiles, fmt.Sprintf("  - {name: p%d, cpu: 1, memory: 1GiB, files: {%s}}\n", i, strings.Join(files, ", ")))
	}
	return loaded(t, edited(t, smallest, "  - name: runpool-standard\n    cpu: 1.5\n    memory: 6GiB\n", strings.Join(profiles, ""),
		"profiles: [runpool-standard]", "profiles: ["+strings.Join(names, ", ")+"]")+"everyProfile: {files: {"+strings.Join(every, ", ")+"}}\n")
}

// TestAFileIsHeldOnce, however many profiles have it.
func TestAFileIsHeldOnce(t *testing.T) {
	const profiles = 20
	path, f := ofMany(t, times("every", 16, "of-every-%d"), make([][]string, profiles)...)
	for i := range 16 {
		sized(t, path, fmt.Sprintf("of-every-%d", i), 1<<20)
	}
	before := heap()
	all := f.ReadFiles(path)
	if held := (heap() - before) >> 20; held > 32 {
		t.Errorf("%d profiles that share 16 MiB hold %d MiB", profiles, held)
	}
	for _, got := range all {
		if got.Err != nil || len(got.Contents) != 16 {
			t.Errorf("a profile has %d files, %v", len(got.Contents), got.Err)
		}
	}
	runtime.KeepAlive(all)
}

// heap is what the program holds.
func heap() int64 {
	runtime.GC()
	var now runtime.MemStats
	runtime.ReadMemStats(&now)
	return int64(now.HeapAlloc)
}

// TestTheFilesOfAllHaveALimit, which counts what Runpool holds. The profile that goes over
// it is closed, and takes no room from those that come after it.
func TestTheFilesOfAllHaveALimit(t *testing.T) {
	path, f := ofMany(t, []string{"/opt/every: every"},
		times("a", 15, "a-%d"), times("b", 15, "b-%d"), times("c", 15, "c-%d"), times("d", 15, "d-%d"), // 61 MiB with that of every profile
		times("e", 17, "e-%d"), // more than a profile may have, and more than is left
		times("f", 4, "f-%d"),  // more than is left
		times("g", 3, "g-%d"),  // all that is left
		append(times("h", 5, "a-%d"), times("i", 5, "b-%d")...),
		[]string{"/opt/one-more: one-more"},
	)
	for name, files := range map[string]int{"a": 15, "b": 15, "c": 15, "d": 15, "e": 17, "f": 4, "g": 3} {
		for i := range files {
			sized(t, path, fmt.Sprintf("%s-%d", name, i), 1<<20)
		}
	}
	sized(t, path, "every", 1<<20)
	sized(t, path, "one-more", 1)
	all := f.ReadFiles(path)
	for i, got := range all {
		at := fmt.Sprintf("%s:%d:5: profiles[%d]: ", path, 5+i, i)
		switch i {
		case 4:
			isRefused(t, got, at+tooMany+"\n"+at+tooMuch)
		case 5, 8:
			isRefused(t, got, at+tooMuch)
		default:
			if got.Err != nil || len(got.Contents) != len(f.Profiles[i].Files) {
				t.Errorf("profile %d has %d files, %v", i, len(got.Contents), got.Err)
			}
		}
	}
}

// TestARefusedProfileHoldsNoMore than its limit while the rest of its files are judged.
func TestARefusedProfileHoldsNoMore(t *testing.T) {
	var p Profile
	for i := range 64 {
		p.Files = append(p.Files, Placed{Name: fmt.Sprint(i)})
	}
	for others, limit := range map[int]int64{0: maxCopied, maxHeld - maxFile: maxFile} {
		before, most := heap(), int64(0)
		taken := shelf{files: map[string]file{}, size: others, read: func(string) file {
			most = max(most, heap())
			return file{data: secret.Hide(strings.Repeat("a", maxFile)), size: maxFile}
		}}
		if got := taken.give(p); got.Err == nil || most-before > limit+4*maxFile {
			t.Errorf("beside %d MiB of others, a profile with 64 MiB holds %d, and is refused with %v", others>>20, (most-before)>>20, got.Err)
		}
	}
}

// having gives a profile these files, each at a place of its own.
func having(names ...string) (p Profile) {
	for i, name := range names {
		p.Files = append(p.Files, Placed{Path: fmt.Sprint("/opt/", i), Name: name})
	}
	return p
}

// ofFull is a shelf whose folder has a file of 1 MiB by any name, but for those that begin
// with wrong, and which counts how often each is read.
func ofFull(read map[string]int) shelf {
	return shelf{files: map[string]file{}, read: func(name string) file {
		read[name]++
		if strings.HasPrefix(name, "wrong") {
			return file{wrong: name}
		}
		return file{data: secret.Hide(name), size: maxFile}
	}}
}

// TestAFileIsReadTwiceAtMost, however many profiles are refused with it: for a file that they
// share, for one of their own, or for the size of all.
func TestAFileIsReadTwiceAtMost(t *testing.T) {
	read := map[string]int{}
	taken, large := ofFull(read), having(append(slices.Repeat([]string{"large"}, 17), "shared")...)
	for i := range 20 {
		for _, p := range []Profile{having("shared", "wrong"), having("shared", fmt.Sprint("wrong-", i)), large} {
			if got := taken.give(p); got.Err == nil || got.Contents != nil {
				t.Errorf("it has %d files, %v; want it refused", len(got.Contents), got.Err)
			}
		}
	}
	for range 20 {
		gets(t, taken.give(having("shared")), [3]string{"/opt/0", "shared"})
	}
	if read["shared"] != 2 || read["wrong"] != 1 || read["wrong-19"] != 1 || read["large"] != 1 {
		t.Errorf("it reads %v", read)
	}
}

// TestAFileIsWholeAfterARefusal: whoever is refused for the size of his files holds not all of
// them, and the next one that has the last of them gets it whole.
func TestAFileIsWholeAfterARefusal(t *testing.T) {
	taken := ofFull(map[string]int{})
	var many []string
	for i := range 17 {
		many = append(many, fmt.Sprint(i))
	}
	if got := taken.give(having(many...)); got.Err == nil {
		t.Error("17 MiB are given to one profile")
	}
	gets(t, taken.give(having("16")), [3]string{"/opt/0", "16"})
}

// TestAFileIsJudgedAgain when it is read again: somebody may have written it meanwhile.
func TestAFileIsJudgedAgain(t *testing.T) {
	read := map[string]int{}
	taken := ofFull(read)
	first := taken.read
	taken.read = func(name string) file {
		if read[name] > 0 {
			return file{wrong: "it is another one"}
		}
		return first(name)
	}
	for _, p := range []Profile{having("a", "wrong"), having("a"), having("a")} {
		if got := taken.give(p); got.Err == nil || got.Contents != nil {
			t.Errorf("it has %d files, %v; want it refused", len(got.Contents), got.Err)
		}
	}
}

// TestAFileCountsOnceForAll, at however many places one profile has it, and is read once.
func TestAFileCountsOnceForAll(t *testing.T) {
	read := map[string]int{}
	taken := ofFull(read)
	taken.size = maxHeld - maxFile
	gets(t, taken.give(having("a", "a", "a")), [3]string{"/opt/0", "a"}, [3]string{"/opt/1", "a"}, [3]string{"/opt/2", "a"})
	if read["a"] != 1 {
		t.Errorf("it reads the file %d times", read["a"])
	}
	if got := taken.give(having("a", "b")); got.Err == nil {
		t.Error("with no room left it gets another file")
	}
}

// TestALargeFileIsNeverHeld: a wrong mount may put anything in the place of a file.
func TestALargeFileIsNeverHeld(t *testing.T) {
	const size = 64 << 20
	path, f := ofFiles(t, "/opt/a: large")
	sized(t, path, "large", 0)
	for name, read := range map[string]func(path string) error{
		path:                    func(path string) error { _, err := Load(path, t.TempDir(), machine, nil); return err },
		inFolder(path, "large"): func(string) error { return f.ReadFiles(path)[0].Err },
	} {
		if err := os.Truncate(name, size); err != nil {
			t.Fatal(err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		err := read(name)
		runtime.ReadMemStats(&after)
		if took := after.TotalAlloc - before.TotalAlloc; err == nil || took > size/2 {
			t.Errorf("for the refusal %v of 64 MiB it took %d MiB of memory", err, took>>20)
		}
	}
}
