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

// old is a configuration of 1.x as it was written.
type old struct {
	given   map[string]document.Value // all that says something, by its path, which is empty for the whole
	wrong   document.Problems
	lacking document.Problems
}

// open takes a file by its paths. What is no field of 1.x is among what is wrong.
func open(top document.Value) *old {
	o := &old{given: map[string]document.Value{"": top}}
	for _, one := range top.Inside() {
		o.take(one)
	}
	return o
}

var number = regexp.MustCompile(`\[[0-9]+\]`)

// form is the path of a value with no number of an item, as the table has it.
func form(v document.Value) string { return number.ReplaceAllString(v.Field, "[]") }

// take keeps a value and all that it has inside. A field with nothing written in it is one that is
// not there, as for 1.x.
func (o *old) take(v document.Value) {
	kind := document.Kind("")
	for path := range fields {
		switch rest, is := strings.CutPrefix(path, form(v)); {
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
		o.refuse(v, "1.x has no such field")
	case v.Kind() == document.Nothing && !strings.HasSuffix(v.Field, "]"):
	case v.Kind() != kind:
		o.refuse(v, fmt.Sprintf("1.x takes a %s here", kind))
	default:
		o.given[v.Field] = v
		for _, inside := range v.Inside() {
			o.take(inside)
		}
	}
}

func (o *old) refuse(v document.Value, what string) {
	o.wrong = append(o.wrong, document.Problem{Place: v.Place, Field: v.Field, What: what})
}

// lacks refuses what only the whole of the file shows. 1.x never served with such a file, and to translate
// it would lose a part of it or make one up.
func (o *old) lacks(v document.Value, what string) {
	o.lacking = append(o.lacking, document.Problem{Place: v.Place, Field: v.Field, What: what})
}

// refused gives all that is wrong. What the whole of the file shows is told when nothing else is, which
// may be why it seems so.
func (o *old) refused() document.Problems {
	all := o.wrong
	if len(all) == 0 {
		all = o.lacking
	}
	all.Sort()
	return all
}

// ids gives the id of each entry of a list, by which the others of the file name it.
func (o *old) ids(list string) (all []string) {
	for _, of := range o.items(list) {
		id := says(o, of+".id", "", name)
		switch {
		case id == "":
			o.lacks(o.given[of], "it has no id")
		case slices.Contains(all, id):
			o.refuse(o.given[of+".id"], "another one has this id")
		}
		all = append(all, id)
	}
	return all
}

// unused refuses each entry of a list whose id no target has in this field.
func (o *old) unused(list, field string) {
	named := map[string]bool{}
	for _, v := range o.given {
		if form(v) == field {
			named[v.Text()] = true
		}
	}
	for _, of := range o.items(list) {
		if id, is := o.given[of+".id"]; is && !named[id.Text()] {
			o.lacks(id, "no target names it")
		}
	}
}

// items gives the path of each thing that a list has.
func (o *old) items(list string) (paths []string) {
	for _, one := range o.given[list].Inside() {
		if _, is := o.given[one.Field]; is {
			paths = append(paths, one.Field)
		}
	}
	return paths
}

// gone gives each place of a field that version 2 does not have, by its path in the table, with the reason.
func (o *old) gone() (all document.Problems) {
	for _, v := range o.inOrder() {
		if why := fields[form(v)]; why != "" {
			all = append(all, document.Problem{Place: v.Place, Field: form(v), What: why})
		}
	}
	return all
}

func (o *old) inOrder() (all []document.Value) {
	for _, v := range o.given {
		all = append(all, v)
	}
	slices.SortFunc(all, func(a, b document.Value) int {
		return cmp.Or(cmp.Compare(a.Place.Line, b.Place.Line), cmp.Compare(a.Place.Column, b.Place.Column))
	})
	return all
}
