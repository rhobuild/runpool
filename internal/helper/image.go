// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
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
// Without it the user has every group that names it: the one of Docker's socket
// is among them. etc is the folder of the files that say so.
//
// They are not read by os/user. In an image that names no user 0 it takes $USER
// and $HOME for the user of this process, so that a variable of the image could
// make its user root.
func lookUp(etc, text string) (identity, error) {
	name, group, _ := strings.Cut(text, ":")
	id, err := lookUpUser(filepath.Join(etc, "passwd"), name)
	if err != nil {
		return identity{}, err
	}
	groups, err := fields(filepath.Join(etc, "group"))
	if err != nil {
		return identity{}, err
	}
	if group != "" {
		if id.group, err = lookUpGroup(groups, group); err != nil {
			return identity{}, err
		}
	}
	id.groups = []uint32{id.group}
	for _, line := range groups {
		one, err := number(line[2])
		named := id.name != "" && slices.Contains(strings.Split(line[3], ","), id.name)
		if group == "" && named && err == nil && !slices.Contains(id.groups, one) {
			id.groups = append(id.groups, one)
		}
	}
	if id.name == "" {
		id.name = name
	}
	return id, nil
}

// lookUpUser finds a user in the file of the users of an image. A number that is
// not there is a user all the same, with no name, of the group 0 and with / for
// its home.
func lookUpUser(path, text string) (identity, error) {
	wanted, named, err := asked(text)
	if err != nil {
		return identity{}, err
	}
	lines, err := fields(path)
	if err != nil {
		return identity{}, err
	}
	for _, line := range lines {
		id := identity{name: line[0], home: line[5]}
		var errUser, errGroup error
		id.user, errUser = number(line[2])
		id.group, errGroup = number(line[3])
		if errUser != nil || errGroup != nil {
			continue // Docker passes over such a line too.
		}
		if named && id.name == text || !named && id.user == wanted {
			return id, nil
		}
	}
	if named {
		return identity{}, fmt.Errorf("the image names no user %q", text)
	}
	return identity{home: "/", user: wanted}, nil
}

// lookUpGroup gives the number of a group that is given by it or by its name.
func lookUpGroup(groups [][]string, text string) (uint32, error) {
	wanted, named, err := asked(text)
	if err != nil || !named {
		return wanted, err
	}
	for _, line := range groups {
		if one, err := number(line[2]); err == nil && line[0] == text {
			return one, nil
		}
	}
	return 0, fmt.Errorf("the image names no group %q", text)
}

// fields gives each line of a file of users or of groups. A line that is short
// has the others empty, and an image with no such file names nobody.
func fields(path string) ([][]string, error) {
	text, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var lines [][]string
	for line := range strings.Lines(string(text)) {
		line = strings.TrimSpace(line)
		if line != "" && line[0] != '#' {
			lines = append(lines, append(strings.Split(line, ":"), make([]string, 6)...))
		}
	}
	return lines, nil
}

// asked tells a number from a name. As in Docker, what can be a number is never
// a name, and one that is too large is an error.
func asked(text string) (wanted uint32, named bool, err error) {
	wanted, err = number(text)
	if text != "" && errors.Is(err, strconv.ErrSyntax) {
		return 0, true, nil
	}
	return wanted, false, err
}

// number reads who a user or a group is. It takes no more than 31 bits, as
// Docker does, so that it is the same number wherever the system wants an int.
// The last of the ones above tells chown to change nothing.
func number(text string) (uint32, error) {
	value, err := strconv.ParseInt(text, 10, 32)
	if err != nil {
		return 0, err
	}
	if value < 0 {
		return 0, fmt.Errorf("%d: %w", value, strconv.ErrRange)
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

// imagePath is where a process of the job looks for programs. Docker gives this
// one to a container whose image has none, and it is not in what the image says.
func imagePath(variables []string) string {
	if path := variable(variables, "PATH"); path != "" {
		return path
	}
	return "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
}

// dockerPath is where Docker's daemon looks for programs: Runpool's first, which
// are in the folder bin. No other process of the capsule is given it, so a job
// finds the programs of its image and not these.
func dockerPath(bin string, variables []string) string {
	return bin + ":" + imagePath(variables)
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

// lacking names all that is not there and a job with these variables needs, so that
// whoever made its image reads it once and whole. bin is the folder of Runpool's programs.
func lacking(bin string, o protocol.Order, variables []string) []string {
	var names []string
	path := dockerPath(bin, variables)
	for _, program := range []string{"dockerd", "containerd", "runc", "iptables", "ip6tables"} {
		if _, ok := find(program, path); !ok {
			names = append(names, "the program "+program)
		}
	}
	// A job calls this one by itself, and its path has no folder of Runpool.
	if _, ok := find("docker", imagePath(variables)); !ok {
		names = append(names, "the program docker")
	}
	for _, program := range []string{o.Runner[0], o.Listener} {
		if !runs(program) {
			names = append(names, "the program "+program)
		}
	}
	if _, err := lookUp("/etc", o.User); err != nil {
		names = append(names, "the user "+o.User)
	}
	if info, err := os.Stat(o.Folder); err != nil || !info.IsDir() {
		names = append(names, "the folder "+o.Folder)
	}
	return names
}

// missing says what a job lacks once it has the files and the variables of its profile,
// which may give what its image lacks and may hide what its image has. Only what the image
// lacks is told as a fault of it.
func missing(now, ofImage []string) error {
	ofBoth := slices.DeleteFunc(slices.Clone(now), func(name string) bool { return !slices.Contains(ofImage, name) })
	switch {
	case len(ofBoth) > 0:
		return lacks(ofBoth)
	case len(now) > 0:
		return fmt.Errorf("the profile hides what its image has, %s: its PATH has to name the folders of the image too, and a file in the place of a program has to be one that runs", strings.Join(now, ", "))
	}
	return nil
}
