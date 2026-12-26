// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package tree

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

// wordsOfDocker is the list of what still names a driver, a runtime or an option
// of Docker outside its adapter.
const wordsOfDocker = "test/tree/testdata/words-of-docker.txt"

// byRight are the folders whose work is Docker itself.
var byRight = map[string]string{
	"internal/engine/docker": "it is the adapter",
	"internal/helper":        "it starts the Docker of a job, inside the capsule, and asks nothing of the engine",
}

// options are the names that Docker's API has for what a container may do and
// what it shares with the machine, and the one of version 1 for a closed bridge.
// One is refused as a field, and as any other name, whatever its first letter.
var options = []string{"Binds", "CapAdd", "CapDrop", "CgroupParent", "CgroupnsMode", "GroupAdd", "IpcMode", "Isolated", "MaskedPaths",
	"NetworkMode", "PidMode", "Privileged", "ReadonlyPaths", "ReadonlyRootfs", "SecurityOpt", "Sysctls", "Tmpfs", "UTSMode", "UsernsMode"}

// inner is where a word begins inside a name: before the V of OpenVolume.
var inner = regexp.MustCompile(`([a-z0-9])([A-Z])`)

// drivers are the words of a text or of a name, in capitals or not. A word that
// ends with a sign is the beginning of a longer one.
var drivers = func() map[string]*regexp.Regexp {
	found := map[string]*regexp.Regexp{}
	for _, word := range []string{"NET_ADMIN", "apparmor=", "cgroupfs", "com.docker.", "crun", "io.containerd.", "ipvlan", "json-file", "kata",
		"macvlan", "no-new-privileges", "overlay2", "runc", "runsc", "seccomp=", "systempaths=", "writable-cgroups"} {
		end := `(?:\b|_)`
		if strings.ContainsAny(word[len(word)-1:], ".=") {
			end = ""
		}
		found[word] = regexp.MustCompile(`(?i)(?:\b|_)` + regexp.QuoteMeta(word) + end)
	}
	return found
}()

// use is one word of Docker in one file.
type use struct{ File, Word string }

// TestTheWordsOfDockerStayInItsAdapter: another engine makes a closed network in
// another way, so what ships asks for the property, and the adapter alone knows
// the driver that gives it.
func TestTheWordsOfDockerStayInItsAdapter(t *testing.T) {
	found, err := usesIn(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadFile(root + "/" + wordsOfDocker)
	if err != nil {
		t.Fatal(err)
	}
	allowed, err := listed(list)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range differences(found, allowed) {
		t.Error(one)
	}
}

// TestNoChangeAddsAWordOfDocker holds the list against the one of the commit
// that the change starts from.
func TestNoChangeAddsAWordOfDocker(t *testing.T) {
	start, err := startOf(root, os.Getenv("GITHUB_ACTIONS") == "true")
	if err != nil {
		t.Skipf("the commit that the change starts from is not at hand: %v", err)
	}
	before, err := fileAt(root, start, wordsOfDocker)
	if err != nil {
		t.Fatal(err)
	}
	now, err := os.ReadFile(root + "/" + wordsOfDocker)
	if err != nil {
		t.Fatal(err)
	}
	more, err := moreThan(before, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range more {
		t.Error(one)
	}
}

// usesIn counts the words of Docker in the code that ships, but for the folders
// that have them by right.
func usesIn(tree fs.FS) (map[use]int, error) {
	found := map[use]int{}
	var failed error
	for _, folder := range []string{"cmd", "internal"} {
		failed = errors.Join(failed, fs.WalkDir(tree, folder, func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if byRight[name] != "" {
					return fs.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			source, err := fs.ReadFile(tree, name)
			if err != nil {
				return err
			}
			words, err := wordsIn(name, source)
			for word, times := range words {
				found[use{name, word}] = times
			}
			return err
		}))
	}
	return found, failed
}

// wordsIn counts the words of Docker in the texts and the names of one file. A
// comment may say what it likes.
func wordsIn(name string, source []byte) (map[string]int, error) {
	parsed, err := parser.ParseFile(token.NewFileSet(), name, source, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	found := map[string]int{}
	count := func(text string) {
		for word, written := range drivers {
			if times := len(written.FindAllStringIndex(text, -1)); times > 0 {
				found[word] += times
			}
		}
	}
	ast.Inspect(parsed, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.Ident:
			for _, option := range options {
				if strings.EqualFold(node.Name, option) {
					found[option]++
				}
			}
			count(inner.ReplaceAllString(node.Name, "$1 $2"))
		case *ast.BasicLit:
			if node.Kind != token.STRING {
				break
			}
			text, unquoted := strconv.Unquote(node.Value)
			if unquoted != nil {
				err = unquoted
			}
			if strings.EqualFold(text, "bridge") { // in a sentence it is any bridge
				found["bridge"]++
			}
			count(text)
		}
		return true
	})
	return found, err
}

// listed reads the list. Each line has the file, the word, how many times it
// stands there and what takes it away.
func listed(list []byte) (map[use]int, error) {
	found := map[use]int{}
	for number, line := range strings.Split(string(list), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) < 4 {
			return nil, fmt.Errorf("%s:%d: want a file, a word, how many times, and what takes it away", wordsOfDocker, number+1)
		}
		one := use{parts[0], parts[1]}
		times, err := strconv.Atoi(parts[2])
		if err != nil || times < 1 {
			return nil, fmt.Errorf("%s:%d: %q is no number of times", wordsOfDocker, number+1, parts[2])
		}
		if found[one] > 0 {
			return nil, fmt.Errorf("%s:%d: %s of %s is there twice", wordsOfDocker, number+1, one.Word, one.File)
		}
		found[one] = times
	}
	return found, nil
}

// differences tells where the code and the list do not agree.
func differences(found, allowed map[use]int) (all []string) {
	both := maps.Clone(found)
	maps.Copy(both, allowed)
	for one := range both {
		switch has, may := found[one], allowed[one]; {
		case has > may:
			all = append(all, fmt.Sprintf("%s: the count of %q is %d, over the %d of the list; ask the engine for the property, and name the driver in its adapter",
				one.File, one.Word, has, may))
		case has < may:
			all = append(all, fmt.Sprintf("%s: the count of %q is %d, under the %d of the list; correct its line", one.File, one.Word, has, may))
		}
	}
	slices.Sort(all)
	return all
}

// moreThan tells what the second list allows and the first does not. A first
// one that is empty was no list yet, so nothing is added to it.
func moreThan(before, now []byte) (all []string, err error) {
	if len(before) == 0 {
		return nil, nil
	}
	had, err := listed(before)
	if err != nil {
		return nil, fmt.Errorf("the list that the change starts from: %w", err)
	}
	has, err := listed(now)
	if err != nil {
		return nil, err
	}
	for one, times := range has {
		if times > had[one] {
			all = append(all, fmt.Sprintf("%s: the change raises the count of %q from %d to %d; correct the code, since this list only loses lines",
				one.File, one.Word, had[one], times))
		}
	}
	slices.Sort(all)
	return all, nil
}

func TestWhatIsAWordOfDocker(t *testing.T) {
	for _, test := range []struct {
		name, source string
		want         map[string]int
	}{
		{"a driver", `var a = "macvlan"`, map[string]int{"macvlan": 1}},
		{"in capitals", `var a = "MacVLAN"`, map[string]int{"macvlan": 1}},
		{"a text of many lines", "var a = `driver: ipvlan\nother: ipvlan`", map[string]int{"ipvlan": 2}},
		{"a text that is written by its codes", `var a = "\x6bata"`, map[string]int{"kata": 1}},
		{"the tag of a field", "type a struct { B string `json:\"runc\"` }", map[string]int{"runc": 1}},
		{"a part of another word", `var a, b = "truncated", "katana"`, nil},
		{"the name of a runtime", `var a = "io.containerd.kata-fc.v2"`, map[string]int{"io.containerd.": 1, "kata": 1}},
		{"an option of a driver", `var a = "com.docker.network.bridge.name"`, map[string]int{"com.docker.": 1}},
		{"a capability by its whole name", `var a = "CAP_NET_ADMIN"`, map[string]int{"NET_ADMIN": 1}},
		{"options of security", `var a = []string{"seccomp=unconfined", "no-new-privileges:true"}`, map[string]int{"seccomp=": 1, "no-new-privileges": 1}},
		{"the bridge that is a driver", `var a = "bridge"`, map[string]int{"bridge": 1}},
		{"any bridge", `var a = "the bridge has no address"`, nil},
		{"a comment", "// the kernel has macvlan\nvar a = 1", nil},
		{"a field that is declared", `type a struct { Privileged bool }`, map[string]int{"Privileged": 1}},
		{"a field that is filled", `var a = b{CapAdd: c}`, map[string]int{"CapAdd": 1}},
		{"a field that is set after", `func a() { b.NetworkMode = "host" }`, map[string]int{"NetworkMode": 1}},
		{"a longer name", `func isIsolatedNow() {}`, nil},
		{"a field of this package alone", `type a struct { privileged bool }`, map[string]int{"Privileged": 1}},
		{"a driver that is a name", `type a struct { Runc string; macvlan bool }`, map[string]int{"runc": 1, "macvlan": 1}},
		{"a driver inside a name", `func OpenMacvlan(kataRuntime string) {}`, map[string]int{"macvlan": 1, "kata": 1}},
		{"a driver in capitals inside a name", `const byIPVLAN = 1`, map[string]int{"ipvlan": 1}},
		{"a name that only looks like one", `var runCapsule, runCI, truncated, bridge = 1, 2, 3, 4`, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			if found, err := wordsIn("a.go", []byte("package a\n"+test.source)); err != nil || !maps.Equal(found, test.want) {
				t.Errorf("found %v, %v; want %v", found, err, test.want)
			}
		})
	}
	if _, err := wordsIn("a.go", []byte("package")); err == nil {
		t.Error("a file that nobody can read passes for one with no word")
	}
}

func TestWhereAWordOfDockerMayStand(t *testing.T) {
	const driver = "package a\nvar a = \"macvlan\"\n"
	for _, test := range []struct{ name, file, source, list, want string }{
		{"in a program", "cmd/a/a.go", driver, "", `cmd/a/a.go: the count of "macvlan" is 1, over the 0 of the list`},
		{"in the port", "internal/engine/a.go", driver, "", `internal/engine/a.go: the count of "macvlan" is 1, over the 0 of the list`},
		{"beside the adapter", "internal/engine/dockerless/a.go", driver, "", `internal/engine/dockerless/a.go: the count of "macvlan" is 1, over the 0 of the list`},
		{"in the adapter", "internal/engine/docker/a.go", driver, "", ""},
		{"under the adapter", "internal/engine/docker/inside/a.go", driver, "", ""},
		{"in the helper", "internal/helper/a.go", driver, "", ""},
		{"in a test", "internal/a_test.go", driver, "", ""},
		{"in what is no program", "internal/a.txt", driver, "", ""},
		{"as often as the list says", "internal/a.go", driver, "internal/a.go macvlan 1 other work", ""},
		{"more often", "internal/a.go", driver + driver[len("package a\n"):], "internal/a.go macvlan 1 other work", `internal/a.go: the count of "macvlan" is 2, over the 1 of the list`},
		{"another word than the one of the list", "internal/a.go", driver, "internal/a.go kata 1 other work",
			`internal/a.go: the count of "kata" is 0, under the 1 of the list internal/a.go: the count of "macvlan" is 1, over the 0 of the list`},
		{"no more", "internal/a.go", "package a", "internal/a.go macvlan 1 other work", `internal/a.go: the count of "macvlan" is 0, under the 1 of the list`},
		{"in a file that left", "internal/b.go", "package a", "internal/a.go macvlan 1 other work", `internal/a.go: the count of "macvlan" is 0, under the 1 of the list`},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree := fstest.MapFS{"cmd/main.go": {Data: []byte("package main")}, "internal/doc.go": {Data: []byte("package internal")}}
			tree[test.file] = &fstest.MapFile{Data: []byte(test.source)}
			found, err := usesIn(tree)
			if err != nil {
				t.Fatal(err)
			}
			allowed, err := listed([]byte(test.list))
			if err != nil {
				t.Fatal(err)
			}
			var told []string
			for _, one := range differences(found, allowed) {
				one, _, _ = strings.Cut(one, ";")
				told = append(told, one)
			}
			if got := strings.Join(told, " "); got != test.want {
				t.Errorf("it told %q; want %q", got, test.want)
			}
		})
	}
	if _, err := usesIn(fstest.MapFS{"internal/a.go": {Data: []byte("package a")}}); err == nil {
		t.Error("a tree without its programs passes for one with no word")
	}
}

func TestTheListOfWordsOnlyLosesLines(t *testing.T) {
	const one, two = "a.go kata 1 other work\n", "a.go kata 2 other work\n"
	for _, test := range []struct{ name, before, now, want string }{
		{"nothing changes", one, one, ""},
		{"a line leaves", one, "# none\n", ""},
		{"a word stands less often", two, one, ""},
		{"there was no list", "", one, ""},
		{"the list was empty", "# none\n", one, `a.go: the change raises the count of "kata" from 0 to 1`},
		{"a word stands more often", one, two, `a.go: the change raises the count of "kata" from 1 to 2`},
		{"a line moves to another file", one, "b.go kata 1 other work\n", `b.go: the change raises the count of "kata" from 0 to 1`},
	} {
		t.Run(test.name, func(t *testing.T) {
			more, err := moreThan([]byte(test.before), []byte(test.now))
			got, _, _ := strings.Cut(strings.Join(more, " "), ";")
			if err != nil || got != test.want {
				t.Errorf("it told %q, %v; want %q", got, err, test.want)
			}
		})
	}
	for _, list := range []string{"a.go kata 1", "a.go kata one other work", "a.go kata 0 other work", one + two} {
		if _, err := listed([]byte(list)); err == nil {
			t.Errorf("the list %q is read with no error", list)
		}
	}
}
