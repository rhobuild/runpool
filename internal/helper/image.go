// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/helper/order"
)

// identity is whom the runner runs as.
type identity struct {
	name   string
	home   string
	user   uint32
	group  uint32
	groups []uint32
}

// lookUp reads the user of an image as Docker reads it: a name or a number,
// alone or with :GROUP. A group that is given is the only one that the user has.
func lookUp(text string) (identity, error) {
	name, group, _ := strings.Cut(text, ":")
	found, groups, err := lookUpUser(name)
	if err != nil {
		return identity{}, err
	}
	first := found.Gid
	if group != "" {
		if first, err = lookUpGroup(group); err != nil {
			return identity{}, err
		}
		groups = []string{first}
	}
	id := identity{name: found.Username, home: found.HomeDir}
	if id.user, err = number(found.Uid); err != nil {
		return identity{}, err
	}
	if id.group, err = number(first); err != nil {
		return identity{}, err
	}
	for _, one := range groups {
		member, err := number(one)
		if err != nil {
			return identity{}, err
		}
		id.groups = append(id.groups, member)
	}
	return id, nil
}

// lookUpUser finds a user with every group of the image that has it: the one of
// Docker's socket is among them. A number that the image does not name is a user
// all the same, of the group 0 and with no home of its own.
func lookUpUser(name string) (*user.User, []string, error) {
	var found *user.User
	if _, err := number(name); err != nil {
		if found, err = user.Lookup(name); err != nil {
			return nil, nil, err
		}
	} else if found, err = user.LookupId(name); err != nil {
		var unknown user.UnknownUserIdError
		if !errors.As(err, &unknown) {
			return nil, nil, err
		}
		return &user.User{Uid: name, Gid: "0", Username: name, HomeDir: "/"}, []string{"0"}, nil
	}
	groups, err := found.GroupIds()
	return found, groups, err
}

// lookUpGroup gives the number of a group that is given by it or by its name.
func lookUpGroup(name string) (string, error) {
	if _, err := number(name); err == nil {
		return name, nil
	}
	found, err := user.LookupGroup(name)
	if err != nil {
		return "", err
	}
	return found.Gid, nil
}

// number reads who a user or a group is. It takes no more than 31 bits, as
// Docker does, so that it is the same number wherever the system wants an int.
// The last of the ones above tells chown to change nothing.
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

// dockerPath is where Docker's daemon looks for programs: Runpool's first. No
// other process of the capsule is given it, so a job finds the programs of its
// image and not these.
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
	// A job calls this one by itself, and it has the path of the image alone.
	if _, ok := find("docker", variable(o.Variables, "PATH")); !ok {
		names = append(names, "the program docker")
	}
	for _, program := range []string{o.Runner[0], o.Listener} {
		if !runs(program) {
			names = append(names, "the program "+program)
		}
	}
	if _, err := lookUp(o.User); err != nil {
		names = append(names, "the user "+o.User)
	}
	if info, err := os.Stat(o.Folder); err != nil || !info.IsDir() {
		names = append(names, "the folder "+o.Folder)
	}
	return names
}
