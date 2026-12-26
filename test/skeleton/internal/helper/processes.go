// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// process is what the kernel says of one in the first fields of its stat.
type process struct {
	pid    int
	name   string
	state  string
	parent int
}

// processes reads every process of a folder like /proc. One that ends while
// it is read is passed over.
func processes(root string) ([]process, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var all []process
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		text, err := os.ReadFile(filepath.Join(root, entry.Name(), "stat"))
		if err != nil {
			continue
		}
		one, err := parseStat(string(text))
		if err != nil {
			return nil, err
		}
		all = append(all, one)
	}
	return all, nil
}

// parseStat reads the first fields. The name stands in parentheses and may
// hold any character, a parenthesis or a space among them, so its end is the
// last one of the line.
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
