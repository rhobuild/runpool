// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// process is what the kernel says of one in the first fields of its stat.
type process struct {
	pid    int
	name   string
	state  string
	parent int
}

// processes reads each process of a folder like /proc. One that ends meanwhile is
// passed over. One that cannot be read is an error, and the others are given
// beside it.
func processes(root string) ([]process, error) {
	entries, failed := os.ReadDir(root)
	var all []process
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		text, err := os.ReadFile(filepath.Join(root, entry.Name(), "stat"))
		if gone(err) {
			continue
		}
		var one process
		if err == nil {
			one, err = parseStat(string(text))
		}
		if err != nil {
			failed = cmp.Or(failed, err)
			continue
		}
		all = append(all, one)
	}
	return all, failed
}

// gone says whether a process ended before it was read. The kernel gives the second
// error when its file was open already.
func gone(err error) bool { return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) }

// parseStat reads the first fields. The name stands in parentheses and may have
// any character in it, a parenthesis too, so its end is the last one of the line.
func parseStat(text string) (process, error) {
	open, end := strings.IndexByte(text, '('), strings.LastIndexByte(text, ')')
	if open < 0 || end < open {
		return process{}, fmt.Errorf("a stat with no name: %q", text)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(text[:open]))
	if err != nil {
		return process{}, fmt.Errorf("a stat with no number: %q", text)
	}
	rest := strings.Fields(text[end+1:])
	if len(rest) < 2 {
		return process{}, fmt.Errorf("a stat that was cut: %q", text)
	}
	parent, err := strconv.Atoi(rest[1])
	if err != nil {
		return process{}, fmt.Errorf("a stat with no parent: %q", text)
	}
	return process{pid: pid, name: text[open+1 : end], state: rest[0], parent: parent}, nil
}

// reap takes the end of a process that was left to PID 1. One that is not taken
// is asked again at the next look.
func reap(pid int) {
	_, _ = syscall.Wait4(pid, nil, syscall.WNOHANG, nil) //nolint:errcheck // the next look sees whether it is gone
}
