// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"fmt"

	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// The limits of the files for the jobs. What is larger belongs in the image of the jobs.
const (
	// maxCopied is for those of one profile, each as often as it has a place: they are
	// copied whole into each capsule, in the few minutes that one has to get ready.
	maxCopied = 16 << 20
	// maxHeld is for the different ones of all the profiles, which Runpool has in its
	// memory as long as it runs.
	maxHeld = 64 << 20
)

// file is one of the folder: what it has, or what is wrong with it.
type file struct {
	data    secret.Text
	size    int
	execute bool
	wrong   string
	held    bool // a profile got it, and its data is here
}

// shelf has the files of the profiles that got theirs, each once by its name, however many
// profiles and places have it. Of every other one that was read it has what was found and
// no data, so whoever is refused for the same one does not have all of his read again.
type shelf struct {
	read  func(name string) file
	files map[string]file
	size  int
}

// give gives a profile its files. One that is refused leaves no data on the shelf, so it
// takes no room from the next. In a folder that stays as it is no file is read more than
// twice: to be judged, and for the first profile that gets it when that is another one.
func (s *shelf) give(p Profile) Files {
	added := map[string]file{}
	s.take(p, added, false)
	problems := s.against(p)
	if len(problems) == 0 {
		s.take(p, added, true) // somebody may have written one since it was judged
		problems = s.against(p)
	}
	if len(problems) > 0 {
		return Files{Err: problems}
	}
	for name, one := range added {
		s.files[name] = one
		s.size += one.size
	}
	var contents []Content
	for _, one := range p.Files {
		got := s.files[one.Name]
		contents = append(contents, Content{Path: one.Path, Data: got.data, Execute: got.execute})
	}
	return Files{Contents: contents}
}

// take reads the files of a profile that nobody has read, or, when it is told so, all that
// the shelf does not hold.
func (s *shelf) take(p Profile, added map[string]file, again bool) {
	size := s.size
	for _, one := range p.Files {
		known, judged := s.files[one.Name]
		if _, has := added[one.Name]; has || known.held || judged && !again {
			continue
		}
		got := s.read(one.Name)
		s.files[one.Name] = file{size: got.size, wrong: got.wrong}
		if size += got.size; size-s.size > maxCopied || size > maxHeld {
			got.data = secret.Text{} // the profile is refused, and the rest is read to be judged
		}
		got.held = true
		added[one.Name] = got
	}
}

// against says what keeps a profile from its files, by what was found of each.
func (s *shelf) against(p Profile) document.Problems {
	var problems document.Problems
	copied, held, seen := 0, s.size, map[string]bool{}
	for _, one := range p.Files {
		got := s.files[one.Name]
		if got.wrong != "" {
			problems = append(problems, one.wrong(got.wrong))
		}
		copied += got.size
		if !got.held && !seen[one.Name] {
			held += got.size
		}
		seen[one.Name] = true
	}
	if copied > maxCopied {
		problems = append(problems, p.wrong(fmt.Sprintf("its files have more than %d MiB, each counted at every place where it goes: "+
			"put what is large in the image of its jobs", maxCopied>>20)))
	}
	if held > maxHeld {
		problems = append(problems, p.wrong(fmt.Sprintf("with its files, those of the profiles have more than %d MiB, each counted once: "+
			"put what is large in the image of the jobs", maxHeld>>20)))
	}
	inOrder(problems)
	return problems
}
