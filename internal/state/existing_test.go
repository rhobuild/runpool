// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// existing is OpenExisting on a machine that gives every instance, and has no room to give.
func existing(ctx context.Context, dir string) (*Store, error) {
	return OpenExisting(ctx, dir, place{})
}

// takes is OpenExisting on this machine, for the version that knows these forms, on a disk
// that may be full.
func (p place) takes(on disk, forms ...string) opener {
	return knows(door{mode: writes, locks: true, on: p, asks: on.asks}, forms...)
}

// TestACommandHasTheInstanceWithTheFolder, from before SQLite may change a byte there until
// the store is closed, and lets go of the folder last.
func TestACommandHasTheInstanceWithTheFolder(t *testing.T) {
	dir := t.TempDir()
	instance := left(t, dir, true)
	before := contents(t, dir)
	claimed, gone := 0, 0
	s := enter(t, place{frees: nothing(t), claims: func(of string) (io.Closer, error) {
		if claimed++; of != instance {
			t.Errorf("the instance %q is claimed; want %q", of, instance)
		}
		wants(t, refused(t, Open, dir), ErrLocked)
		if !maps.Equal(contents(t, dir), before) {
			t.Error("the folder changed before the instance was claimed")
		}
		return had(func() error {
			gone++
			wants(t, refused(t, Open, dir), ErrLocked)
			return nil
		}), nil
	}}.takes(disk{}, counted), dir)
	if claimed != 1 || gone != 0 || s.Instance() != instance {
		t.Errorf("the store of %q claimed its instance %d times, and let it go %d times", s.Instance(), claimed, gone)
	}
	update(t, s, func(tx *Tx) error { return count(tx, "a command", 1) })
	closed(t, s)
	if gone != 1 {
		t.Errorf("a store that was closed let its instance go %d times", gone)
	}
	if got := counts(t, enter(t, controller(counted), dir)); got[theController] != 1 || got["a command"] != 1 {
		t.Errorf("the next controller finds the changes %v", got)
	}
}

// TestACommandThatIsRefusedLeavesTheFolder as it was, with no file more and none less, and
// free. SQLite leaves two beside a store that it only reads. In one that it may write it takes
// the log into the file, and undoes a change that was cut.
func TestACommandThatIsRefusedLeavesTheFolder(t *testing.T) {
	taken := errors.New("somebody else has it")
	stopped := func(forms ...string) func(*testing.T) string {
		return func(t *testing.T) string { return lived(t, forms...) }
	}
	killed := func(last string) func(*testing.T) string {
		return func(t *testing.T) string {
			made, dir := lived(t, first), t.TempDir()
			update(t, enter(t, controller(first), made), func(tx *Tx) error {
				_, err := tx.tx.ExecContext(tx.ctx, last)
				return err
			})
			asKilled(t, made, dir)
			return dir
		}
	}
	begun := func(t *testing.T) string {
		dir := t.TempDir()
		byHand(t, dir, "PRAGMA journal_mode = WAL")
		return dir
	}
	changed := func(statements string) func(*testing.T) string {
		return func(t *testing.T) string {
			dir := lived(t, first)
			byHand(t, dir, statements)
			return dir
		}
	}
	cut := func(t *testing.T) string {
		files, _ := cutInAChange(t)
		return folder(t, files)
	}
	undone := func(t *testing.T) string { // with a journal that says so
		dir := lived(t, first)
		replace(t, dir, File+"-journal", string(make([]byte, 512)))
		return dir
	}
	kept := func(t *testing.T) string {
		if os.Getuid() == 0 {
			t.Skip("root writes every file")
		}
		dir := lived(t, first)
		if err := os.Chmod(filepath.Join(dir, File), 0o400); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	for name, c := range map[string]struct {
		make  func(t *testing.T) string
		forms []string
		want  error
	}{
		"of an older version":                  {stopped(first), []string{first, second}, ErrOlder},
		"of an older version that was killed":  {killed("UPDATE host SET instance = 'in the log'"), []string{first, second}, ErrOlder},
		"of a newer version":                   {stopped(first, second), []string{first}, ErrNewer},
		"with no table of its instance":        {changed("DROP TABLE host"), []string{first}, ErrDamaged},
		"whose log takes its instance away":    {killed("DELETE FROM host"), []string{first}, ErrDamaged},
		"that a first start began":             {begun, []string{first}, ErrNoState},
		"with a change that was cut":           {cut, []string{form1}, ErrCut},
		"of an older version, once cut":        {undone, []string{first, second}, ErrOlder},
		"that may not be written":              {kept, []string{first}, fs.ErrPermission},
		"whose instance somebody has":          {stopped(first), []string{first}, taken},
		"whose instance is in its log alone":   {killed("UPDATE host SET instance = 'in the log'"), []string{first}, taken},
		"that was a copy until now, of others": {changed("PRAGMA journal_mode = DELETE"), []string{first}, taken},
	} {
		t.Run(name, func(t *testing.T) {
			dir := c.make(t)
			before, asked := contents(t, dir), 0
			by := place{frees: nothing(t), claims: func(string) (io.Closer, error) { asked++; return nil, taken }}.takes(disk{}, c.forms...)
			wants(t, refused(t, by, dir), c.want)
			unchanged(t, dir, before)
			if asked > 1 {
				t.Errorf("the machine was asked %d times", asked)
			}
			isFree(t, dir)
		})
	}
}

// isFree wants a folder that nobody holds.
func isFree(t *testing.T, dir string) {
	t.Helper()
	lock, err := hold(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := release(lock); err != nil {
		t.Fatal(err)
	}
}

// TestACommandOnAFullDiskIsToldSo, and asks for no room: what would be removed is what it
// has not judged yet. It lets go of all that it had, and leaves the folder as it was. SQLite
// itself would find out late, with a store that was a copy until now already changed.
func TestACommandOnAFullDiskIsToldSo(t *testing.T) {
	onEachDisk(t, func(t *testing.T, on disk) {
		for _, last := range []string{"stopped", "killed", "a copy"} {
			instance := left(t, on.folder, last == "killed")
			if last == "a copy" {
				byHand(t, on.folder, "PRAGMA journal_mode = DELETE")
			}
			before := contents(t, on.folder)
			claimed, has := 0, 0
			by := place{frees: nothing(t), claims: func(string) (io.Closer, error) {
				claimed++
				has++
				return had(func() error { has--; return nil }), nil
			}}.takes(on, counted)
			on.fill(t)
			err := refused(t, by, on.folder)
			on.free(t)
			wants(t, err, ErrDiskFull)
			if claimed != 1 || has != 0 || strings.Contains(err.Error(), "\n") {
				t.Errorf("it claimed %d instances and still has %d, and the refusal is %v", claimed, has, err)
			}
			unchanged(t, on.folder, before)
			s := enter(t, by, on.folder)
			if s.Instance() != instance {
				t.Errorf("with room again the store is of %q; want %q", s.Instance(), instance)
			}
			closed(t, s)
		}
	})
}
