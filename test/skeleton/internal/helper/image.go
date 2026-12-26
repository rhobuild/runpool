// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/order"
)

// identity is whom the runner runs as.
type identity struct {
	name   string
	home   string
	user   uint32
	group  uint32
	groups []uint32
}

// lookUp finds a user of the image, with every group that he is in: the one
// of Docker's socket is among them.
func lookUp(name string) (identity, error) {
	found, err := user.Lookup(name)
	if err != nil {
		return identity{}, err
	}
	id := identity{name: found.Username, home: found.HomeDir}
	if id.user, err = number(found.Uid); err != nil {
		return identity{}, err
	}
	if id.group, err = number(found.Gid); err != nil {
		return identity{}, err
	}
	groups, err := found.GroupIds()
	if err != nil {
		return identity{}, err
	}
	for _, group := range groups {
		one, err := number(group)
		if err != nil {
			return identity{}, err
		}
		id.groups = append(id.groups, one)
	}
	return id, nil
}

// number reads who a user or a group is. It takes no more than 31 bits, so that
// it is the same number wherever the system wants an int. systemd advises against
// the ones above, and the last of them tells chown to change nothing.
func number(text string) (uint32, error) {
	value, err := strconv.ParseUint(text, 10, 31)
	if err != nil {
		return 0, err
	}
	return uint32(value), nil
}

// variable gives the last value of a name in a list of variables, which is
// the one that counts.
func variable(variables []string, name string) string {
	value := ""
	for _, one := range variables {
		if text, ok := strings.CutPrefix(one, name+"="); ok {
			value = text
		}
	}
	return value
}

// dockerPath is where Docker's daemon looks for programs: ours first. No
// other process of the capsule is given it, so a job finds the programs of
// its image and not ours.
func dockerPath(variables []string) string {
	return order.BinFolder + ":" + variable(variables, "PATH")
}

// find looks for a program in a list of folders, as a shell does.
func find(name, path string) (string, bool) {
	for folder := range strings.SplitSeq(path, ":") {
		whole := filepath.Join(folder, name)
		if filepath.IsAbs(whole) && runs(whole) {
			return whole, true
		}
	}
	return "", false
}

func runs(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// lacking names all that the image has not and a job needs, so that whoever
// made the image reads it once and whole.
func lacking(o order.Order) []string {
	var names []string
	path := dockerPath(o.Variables)
	for _, program := range []string{"dockerd", "containerd", "runc", "iptables", "ip6tables"} {
		if _, ok := find(program, path); !ok {
			names = append(names, "the program "+program)
		}
	}
	for _, program := range []string{o.Runner[0], o.Listener} {
		if !runs(program) {
			names = append(names, "the program "+program)
		}
	}
	if _, err := lookUp(o.User); err != nil {
		names = append(names, fmt.Sprintf("the user %s", o.User))
	}
	if info, err := os.Stat(o.Folder); err != nil || !info.IsDir() {
		names = append(names, "the folder "+o.Folder)
	}
	return names
}
