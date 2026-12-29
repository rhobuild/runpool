// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package v1

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/config/document"
)

// source is a configuration of 1.x as it was written, and what is wrong in it.
type source struct {
	values       map[string]document.Value // all that says something, by its path, which is empty for the whole
	invalid      document.Problems         // what one value shows
	inconsistent document.Problems         // what only the whole of the file shows
}

// newSource takes a file by its paths. A field that 1.x does not have is invalid.
func newSource(top document.Value) *source {
	s := &source{values: map[string]document.Value{"": top}}
	for _, v := range top.Inside() {
		s.collect(v)
	}
	return s
}

var itemIndex = regexp.MustCompile(`\[[0-9]+\]`)

// fieldKey is the path of a value with no number of an item, as the table of fields has it.
func fieldKey(v document.Value) string { return itemIndex.ReplaceAllString(v.Field, "[]") }

// collect keeps a value and all that it has inside. A field with nothing written in it is one that is
// not there, as for 1.x.
func (s *source) collect(v document.Value) {
	kind := document.Kind("")
	for path := range fields {
		switch rest, is := strings.CutPrefix(path, fieldKey(v)); {
		case !is:
		case rest == "":
			kind = document.Text
		case strings.HasPrefix(rest, "."):
			kind = document.Mapping
		case strings.HasPrefix(rest, "[]"):
			kind = document.List
		}
	}
	switch {
	case kind == "":
		s.addInvalid(v, "1.x has no such field")
	case v.Kind() == document.Nothing && !strings.HasSuffix(v.Field, "]"):
	case v.Kind() != kind:
		s.addInvalid(v, fmt.Sprintf("1.x takes a %s here", kind))
	default:
		s.values[v.Field] = v
		for _, inside := range v.Inside() {
			s.collect(inside)
		}
	}
}

// addInvalid refuses a value that 1.x does not read.
func (s *source) addInvalid(v document.Value, what string) {
	s.invalid = append(s.invalid, document.Problem{Place: v.Place, Field: v.Field, What: what})
}

// addInconsistent refuses what only the whole of the file shows. 1.x never served with such a file, and
// to translate it would lose a part of it or make one up.
func (s *source) addInconsistent(v document.Value, what string) {
	s.inconsistent = append(s.inconsistent, document.Problem{Place: v.Place, Field: v.Field, What: what})
}

// problems gives all that is wrong. What the whole of the file shows is told when nothing else is, which
// may be why it seems so.
func (s *source) problems() document.Problems {
	all := s.invalid
	if len(all) == 0 {
		all = s.inconsistent
	}
	all.Sort()
	return all
}

// uniqueIDs gives the id of each item of a list, by which the others of the file name it, and refuses one
// that two have.
func (s *source) uniqueIDs(list string) (ids []string) {
	for _, item := range s.itemPaths(list) {
		id := valueOr(s, item+".id", "", parseName)
		switch {
		case id == "":
			s.addInconsistent(s.values[item], "it has no id")
		case slices.Contains(ids, id):
			s.addInvalid(s.values[item+".id"], "another one has this id")
		}
		ids = append(ids, id)
	}
	return ids
}

// rejectUnused refuses each item of a list whose id no target has in this field.
func (s *source) rejectUnused(list, field string) {
	used := map[string]bool{}
	for _, v := range s.values {
		if fieldKey(v) == field {
			used[v.Text()] = true
		}
	}
	for _, item := range s.itemPaths(list) {
		if id, is := s.values[item+".id"]; is && !used[id.Text()] {
			s.addInconsistent(id, "no target names it")
		}
	}
}

// itemPaths gives the path of each item of a list, but for those that are invalid.
func (s *source) itemPaths(list string) (paths []string) {
	for _, item := range s.values[list].Inside() {
		if _, is := s.values[item.Field]; is {
			paths = append(paths, item.Field)
		}
	}
	return paths
}

// removed gives each place of a field that version 2 does not have, by its path in the table of fields, with
// the reason.
func (s *source) removed() (all document.Problems) {
	for _, v := range s.sortedValues() {
		if reason := fields[fieldKey(v)]; reason != "" {
			all = append(all, document.Problem{Place: v.Place, Field: fieldKey(v), What: reason})
		}
	}
	return all
}

// sortedValues gives them in the order of the file.
func (s *source) sortedValues() (sorted []document.Value) {
	for _, v := range s.values {
		sorted = append(sorted, v)
	}
	slices.SortFunc(sorted, func(a, b document.Value) int {
		return cmp.Or(cmp.Compare(a.Place.Line, b.Place.Line), cmp.Compare(a.Place.Column, b.Place.Column))
	})
	return sorted
}
