// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package image

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/tools/build/iptables"
	"github.com/rhobuild/runpool/v2/tools/oci"
)

// contents are what the image has over its base, by their names in Folder and in the
// root of the image alike.
func contents() []string { return append(Programs(), "runpool-tools", "licences") }

// judge refuses an image that is not the base with the files of Folder over it, each one
// with the time of the commit, that has any other file, that says of itself anything but
// the words, or that starts in another way than the Dockerfile asks.
func judge(made, below *oci.Layout, root string, architectures []string, says words, of time.Time) error {
	var wrong []error
	if got := made.Annotations(); !maps.Equal(got, says) {
		wrong = append(wrong, fmt.Errorf("its index has the annotations %q, and not %q", got, says))
	}
	if made.Len() != len(architectures) {
		wrong = append(wrong, fmt.Errorf("its index names %d images, and not one for each of %q", made.Len(), architectures))
	}
	for _, architecture := range architectures {
		if err := judgeOne(made, below, root, architecture, says, of); err != nil {
			wrong = append(wrong, fmt.Errorf("%s: %w", architecture, err))
		}
	}
	return errors.Join(wrong...)
}

func judgeOne(made, below *oci.Layout, root, architecture string, says words, of time.Time) error {
	one, got, err := read(made, architecture)
	if err != nil {
		return err
	}
	bare, want, err := read(below, architecture)
	if err != nil {
		return fmt.Errorf("the base: %w", err)
	}
	if err := own(Folder(root, architecture), of, want); err != nil {
		return err
	}
	labels := words{}
	maps.Copy(labels, bare.Labels)
	maps.Copy(labels, says)
	wrong := slices.Concat(settings(one, labels), differences(got, want), silences(got), strays(got))
	if !reflect.DeepEqual(one.Rest, bare.Rest) {
		wrong = append(wrong, fmt.Errorf("the rest of its settings is %+v, and that of the base %+v", one.Rest, bare.Rest))
	}
	program := "/runpool-tools/" + iptables.Program
	if sum, _ := iptables.Checksum(architecture); got[program].SHA256 != sum {
		wrong = append(wrong, fmt.Errorf("%s is not the one that its recipe gives", program))
	}
	return errors.Join(wrong...)
}

// notices are the texts that go with the parts whose terms ask for them, by the names
// that they have in the image. What the image has is compared with what was gathered;
// this says that it was gathered.
func notices() []string {
	all := []string{
		"/licences/runpool/LICENSE", "/licences/runpool/NOTICE", "/licences/go/LICENSE",
		"/licences/modernc.org/libc@*/LICENSE-3RD-PARTY.md", // it is compiled from musl
		"/runpool-tools/NOTICE", "/runpool-tools/licences/gcc/copyright", "/runpool-tools/licences/gcc/GPL-3",
	}
	for _, source := range iptables.Sources() {
		all = append(all, "/runpool-tools/licences/"+source.Name)
	}
	return all
}

// silences tells each notice that an image does not have, or has with no text.
func silences(got map[string]oci.File) []error {
	var all []error
	for _, notice := range notices() {
		if !slices.ContainsFunc(slices.Collect(maps.Values(got)), func(file oci.File) bool {
			is, err := path.Match(notice, file.Path)
			return is && err == nil && file.Size > 0
		}) {
			all = append(all, fmt.Errorf("the notice %s is missing", notice))
		}
	}
	return all
}

// strays tells what the folder of iptables has otherwise than its recipe leaves it. It is
// made before the image, maybe long before, and the second build of `go tool check image`
// gets the same one, so nothing else would tell.
func strays(got map[string]oci.File) []error {
	const top = "/runpool-tools"
	known := append(notices(), top, top+"/licences", top+"/licences/gcc", top+"/"+iptables.Program)
	var all []error
	for _, name := range iptables.Names() {
		name = top + "/" + name
		known = append(known, name)
		if got[name].Link != iptables.Program {
			all = append(all, fmt.Errorf("%s is no name of the program", name))
		}
	}
	if text := sha256.Sum256([]byte(iptables.Notice())); got[top+"/NOTICE"].SHA256 != hex.EncodeToString(text[:]) {
		all = append(all, fmt.Errorf("%s/NOTICE is not the one of this recipe", top))
	}
	for _, name := range slices.Sorted(maps.Keys(got)) {
		if strings.HasPrefix(name, top+"/") && !slices.Contains(known, name) {
			all = append(all, fmt.Errorf("%s is nothing that the recipe of iptables leaves", name))
		}
	}
	return all
}

// settings tells what an image has otherwise than the Dockerfile and the words ask.
func settings(one *oci.Image, labels words) []error {
	var wrong []error
	if one.User != "0" {
		wrong = append(wrong, fmt.Errorf("its user is %q, and not 0", one.User))
	}
	if !slices.Equal(one.Entrypoint, []string{"/runpool"}) || !slices.Equal(one.Command, []string{"serve"}) {
		wrong = append(wrong, fmt.Errorf("it starts %q with %q, and not /runpool with serve", one.Entrypoint, one.Command))
	}
	if !maps.Equal(one.Labels, labels) {
		wrong = append(wrong, fmt.Errorf("it has the labels %q, and not %q", one.Labels, labels))
	}
	return wrong
}

// read gives the image of one architecture, and its files by their paths.
func read(from *oci.Layout, architecture string) (*oci.Image, map[string]oci.File, error) {
	one, err := from.Image(architecture)
	if err != nil {
		return nil, nil, err
	}
	files, err := one.Files()
	if err != nil {
		return nil, nil, err
	}
	all := map[string]oci.File{}
	for _, file := range files {
		all[file.Path] = file
	}
	return one, all, nil
}

// own lays our files over those of the base, by the paths that they have in the image.
// Each one has the time of the commit there, whenever it was written here.
func own(folder string, of time.Time, over map[string]oci.File) error {
	for _, top := range contents() {
		err := filepath.WalkDir(filepath.Join(folder, top), func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			inside, err := filepath.Rel(folder, name)
			if err != nil {
				return err
			}
			file := oci.File{Path: path.Join("/", filepath.ToSlash(inside)), Mode: entry.Type() | rights(entry), Time: of.Unix(), Owner: "0:0"}
			switch {
			case entry.Type() == fs.ModeSymlink:
				file.Link, err = os.Readlink(name)
			case entry.Type().IsRegular():
				var content []byte
				content, err = os.ReadFile(name)
				sum := sha256.Sum256(content)
				file.SHA256, file.Size = hex.EncodeToString(sum[:]), int64(len(content))
			}
			over[file.Path] = file
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// differences tells each path that is not in both, or not the same.
func differences(got, want map[string]oci.File) []error {
	var all []error
	for _, name := range slices.Sorted(maps.Keys(want)) {
		is, there := got[name]
		switch {
		case !there:
			all = append(all, fmt.Errorf("%s is missing", name))
		case is != want[name]:
			all = append(all, fmt.Errorf("%s is %+v, and not %+v", name, is, want[name]))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(got)) {
		if _, asked := want[name]; !asked {
			all = append(all, fmt.Errorf("%s is neither of the base nor of ours", name))
		}
	}
	return all
}
