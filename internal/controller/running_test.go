// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"testing"
	"testing/fstest"
)

// TestAControllerIsKnownByItsWholeName in the list of the kernel. With no such list nobody knows whether
// it runs, which is an error, and never one that stopped.
func TestAControllerIsKnownByItsWholeName(t *testing.T) {
	t.Parallel()
	const line = "0000000000000000: 00000002 00000000 00010000 0001 01 31337"
	const list = "Num       RefCount Protocol Flags    Type St Inode Path\n" + line + "\n" + line + " /run/docker.sock\n" + line
	for name, c := range map[string]struct {
		file, text string
		runs, says bool
	}{
		"its own":                     {"net/unix", list + " @runpool-controller-0a1b2c3d\n", true, true},
		"none":                        {"net/unix", list + "\n", false, true},
		"that of another instance":    {"net/unix", list + " @runpool-controller-0a1b2c3d4\n", false, true},
		"a file, which anybody makes": {"net/unix", list + " /tmp/a @runpool-controller-0a1b2c3d\n", false, true},
		"there is no list":            {"net/tcp", list, false, false},
		"it is another file":          {"net/unix", "sockets: used 12\n", false, false},
		"it is empty":                 {"net/unix", "", false, false},
	} {
		runs, err := Running(fstest.MapFS{c.file: {Data: []byte(c.text)}}, "0a1b2c3d")
		if runs != c.runs || (err == nil) != c.says {
			t.Errorf("%s: %t, %v; want %t", name, runs, err, c.runs)
		}
	}
}
