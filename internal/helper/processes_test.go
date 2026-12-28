// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"fmt"
	"io/fs"
	"os"
	"slices"
	"syscall"
	"testing"
)

func TestAProcessIsReadWhateverItsName(t *testing.T) {
	for _, test := range []struct {
		text string
		want process
	}{
		{"17 (Runner.Worker) S 1 17 17 0", process{17, "Runner.Worker", "S", 1}},
		{"18 (a) Z (b)) R 17 1", process{18, "a) Z (b)", "R", 17}},
		{"20 (cut", process{}},
		{"22 (name) S x", process{}},
		{"", process{}},
	} {
		if got, err := parseStat(test.text); got != test.want || (err == nil) != (test.want != process{}) {
			t.Errorf("%q is %+v, %v", test.text, got, err)
		}
	}
}

// machine is a folder like /proc that a test changes.
type machine struct {
	t    *testing.T
	root string
}

func (m machine) set(pid int, name, state string, parent int) {
	m.t.Helper()
	put(m.t, fmt.Sprintf("%s/%d/stat", m.root, pid), fmt.Sprintf("%d (%s) %s %d 0", pid, name, state, parent), 0o644)
}

// spoil makes a process one that nobody can read.
func (m machine) spoil(pid int) {
	m.t.Helper()
	put(m.t, fmt.Sprintf("%s/%d/stat", m.root, pid), "no process", 0o644)
}

func (m machine) end(pid int) {
	m.t.Helper()
	if err := os.RemoveAll(fmt.Sprintf("%s/%d", m.root, pid)); err != nil {
		m.t.Fatal(err)
	}
}

// TestAProcessThatCannotBeReadHidesNoOther, and one that ended meanwhile is no failure.
func TestAProcessThatCannotBeReadHidesNoOther(t *testing.T) {
	m := machine{t, t.TempDir()}
	m.set(1, "helper", "S", 0)
	if err := os.MkdirAll(m.root+"/2", 0o755); err != nil {
		t.Fatal(err)
	}
	m.spoil(3)
	m.set(4, "last", "S", 1)
	put(t, m.root+"/self/stat", "no number", 0o644)
	want := []process{{1, "helper", "S", 0}, {4, "last", "S", 1}}
	if all, err := processes(m.root); err == nil || !slices.Equal(all, want) {
		t.Errorf("%+v, %v", all, err)
	}
	m.end(3)
	if all, err := processes(m.root); err != nil || !slices.Equal(all, want) {
		t.Errorf("%+v, %v", all, err)
	}
	// Only the kernel gives this one, and no folder of files does.
	if ended := (&fs.PathError{Op: "read", Path: "/proc/2/stat", Err: syscall.ESRCH}); !gone(ended) {
		t.Errorf("%v is told as a failure", ended)
	}
}
