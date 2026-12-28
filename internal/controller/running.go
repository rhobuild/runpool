// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

// Running says whether a program has the name of an instance: its controller, that of a copy of its
// folder, or a command that takes the place of both. It reads that in proc, which is /proc, and tries
// nothing, since a controller that starts at that moment would be refused the name.
//
// The kernel shows there the names of the network of whoever reads. So the reader has to be on that of
// the machine, as each controller is, or it finds none. What cannot be read is an error, and says
// nothing of the controller.
func Running(proc fs.FS, instance string) (bool, error) {
	running, err := listed(proc, nameOf(instance))
	if err != nil {
		return false, fmt.Errorf("find out whether a controller runs, in the list of the sockets of this system: %w", err)
	}
	return running, nil
}

// listed looks for a socket by its whole name. Each line has it in the last of eight columns, and has
// seven when the socket has no name. It is written there as it is, so one of a file may have spaces.
func listed(proc fs.FS, name string) (bool, error) {
	file, err := proc.Open("net/unix")
	if err != nil {
		return false, err
	}
	defer file.Close()
	lines := bufio.NewScanner(file)
	if !lines.Scan() || !strings.HasPrefix(strings.TrimSpace(lines.Text()), "Num") {
		return false, errors.Join(errors.New("it does not begin with the names of its columns"), lines.Err())
	}
	for lines.Scan() {
		if columns := strings.Fields(lines.Text()); len(columns) == 8 && columns[7] == name {
			return true, nil
		}
	}
	return false, lines.Err()
}
