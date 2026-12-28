// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// longestVariable is what Linux takes of one variable when it starts a program: its
// name, its = and its value, and the byte that ends them.
const longestVariable = 128 << 10

var variableForm = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// variableName refuses the variables by which the runner, GitHub, Runpool and the
// Docker of a job are told what to do. The runner looks at no capitals in its own.
func variableName(name string) error {
	upper := strings.ToUpper(name)
	begins := func(with string) bool { return strings.HasPrefix(upper, with) }
	switch {
	case !variableForm.MatchString(name):
		return errors.New("the name of a variable has letters from A to Z, digits and _, and begins with no digit")
	case begins("ACTIONS_RUNNER_INPUT_"):
		return errors.New("GitHub's runner takes its own options from the variables that begin with ACTIONS_RUNNER_INPUT_")
	case begins("GITHUB_"):
		return errors.New("the variables that begin with GITHUB_ are those that GitHub gives to a job")
	case begins("RUNPOOL_"):
		return errors.New("the variables that begin with RUNPOOL_ are of Runpool itself")
	case begins("RUNNER_") && name != "RUNNER_TOOL_CACHE":
		return errors.New("the variables that begin with RUNNER_ are given to a job by GitHub's runner, or to the runner by Runpool, but for RUNNER_TOOL_CACHE")
	case slices.Contains([]string{"DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_CERT_PATH", "DOCKER_TLS", "DOCKER_TLS_VERIFY"}, upper):
		return errors.New("it says where Docker is and how to reach it, and each job has a Docker of its own at the usual place")
	}
	return nil
}

func oneVariable(name, value string) (Variable, error) {
	with, before := "its name", ""
	if name == "PATH" { // The Docker of a job looks for programs in that folder first.
		with, before = "its name, and with "+protocol.BinFolder+" before it for Docker,", protocol.BinFolder+":"
	}
	if len(name)+len("=")+len(before)+len(value)+1 > longestVariable {
		return Variable{}, fmt.Errorf("with %s it has more than %d KiB, and Linux starts no program with it", with, longestVariable>>10)
	}
	return Variable{name, value}, nil
}

// closed are the places of a job that Linux, Docker or Runpool fill. In the images of
// Ubuntu /var/run and /var/lock are links into /run.
var closed = []string{
	"/proc", "/sys", "/dev", "/run", "/var/run", "/var/lock",
	"/.dockerenv", "/etc/resolv.conf", "/etc/hosts", "/etc/hostname", "/etc/mtab",
	path.Dir(protocol.Path), capsule.CacheFolder, capsule.DockerFolder,
}

// ofUsers are the files by which Runpool knows the user of an image. It reads them before
// it puts any file, since whose a file is depends on them.
var ofUsers = []string{"/etc/passwd", "/etc/group"}

// placeInJob refuses a file where one of the closed places is, in it or on its way.
func placeInJob(text string) error {
	if _, err := wholePath(text); err != nil {
		return err
	}
	for _, place := range ofUsers {
		if text == place || inside(text, place) {
			return fmt.Errorf("%s says who the users of the image are, and a job runs as the one that the image names there: change it in the image", place)
		}
	}
	for _, place := range closed {
		switch {
		case text == place, inside(text, place):
			return fmt.Errorf("%s is filled by Linux, Docker or Runpool, and no file goes there", place)
		case inside(place, text):
			return fmt.Errorf("it is a folder, since %s is in it", place)
		}
	}
	return nil
}

func inside(one, folder string) bool { return strings.HasPrefix(one, folder+"/") }

// onePlaced takes the name of a file in the folder of files, which nothing leaves.
func onePlaced(place, name string) (Placed, error) {
	if _, err := asWritten(name); err != nil {
		return Placed{}, err
	}
	if !fs.ValidPath(name) || name == "." {
		return Placed{}, errors.New("it has to be a name in the folder files, or a path from there on, with no / at its ends and no // , . or .. in it")
	}
	if err := tooLong(name); err != nil {
		return Placed{}, err
	}
	return Placed{Path: place, Name: name}, nil
}

// layout is where the files of one list go.
type layout struct {
	files map[string]document.Value // by their places
	// below has for each folder the files that are in it, at any depth.
	below map[string][]document.Value
}

func layoutOf(files []document.Value) layout {
	all := layout{map[string]document.Value{}, map[string][]document.Value{}}
	for _, v := range files {
		all.files[v.Name()] = v
		for folder := range foldersOf(v.Name()) {
			all.below[folder] = append(all.below[folder], v)
		}
	}
	return all
}

// places refuses a file whose place is a folder of another one. A profile may have the
// place of everyProfile again, since its own file wins.
func (j judge) places() {
	every := j.taken["everyProfile.files"]
	j.nested(every, layout{})
	ofAll := layoutOf(every)
	for i := range j.Profiles {
		j.nested(j.taken[item("profiles", i)+".files"], ofAll)
	}
}

// nested tells of each two places once, by the nearest of the others. What every
// profile has wrong by itself is not told again for one.
func (j judge) nested(own []document.Value, ofAll layout) {
	mine := map[string]document.Value{}
	for _, v := range own {
		mine[v.Name()] = v
	}
	for _, v := range own {
		_, known := ofAll.files[v.Name()]
		for folder := range foldersOf(v.Name()) {
			outer, isMine := mine[folder]
			shared, isShared := ofAll.files[folder]
			if known && isShared || !isMine && !isShared {
				continue
			}
			if !isMine {
				outer = shared
			}
			j.refuse(v.Key, v.Field, fmt.Sprintf("line %d puts a file at a folder of this place", outer.Key.Line))
			break
		}
		// One that the profile has too was told above, at its own place.
		inner := slices.IndexFunc(ofAll.below[v.Name()], func(inner document.Value) bool {
			_, again := mine[inner.Name()]
			return !again
		})
		if inner >= 0 && !known {
			j.refuse(v.Key, v.Field, fmt.Sprintf("line %d puts a file inside this place, which would have to be a folder",
				ofAll.below[v.Name()][inner].Key.Line))
		}
	}
}

// foldersOf gives the folders of a place, from the nearest on.
func foldersOf(place string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for {
			end := strings.LastIndexByte(place, '/')
			if end <= 0 || !yield(place[:end]) {
				return
			}
			place = place[:end]
		}
	}
}
