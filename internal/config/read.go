// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/config/document"
)

// Parse reads a configuration. The name is the one of its file, for the places, and
// the architecture is that of the machine, in any of its spellings, among them the
// one of runtime.GOARCH. Its error is document.Problems, with all that is wrong in
// the order of the file.
func Parse(name string, data []byte, architecture string) (*File, error) {
	f, _, err := parse(name, data, architecture)
	return f, err
}

// parse gives as well what the file says in apiVersion, when that is of another
// version.
func parse(name string, data []byte, architecture string) (f *File, other string, err error) {
	r := reading{told: map[document.Place]bool{}, taken: map[string][]document.Value{}, refused: map[string]bool{}}
	top, err := document.Read(name, data, names(new(File).fields()))
	if err != nil && !errors.As(err, &r.problems) {
		return nil, "", err
	}
	if top.Kind() != document.Mapping { // nothing of it can be read
		return nil, "", r.problems
	}
	for _, p := range r.problems {
		r.told[p.Place] = true
	}
	if other, err := r.otherVersion(top); err != nil {
		return nil, other, err
	}
	f = new(File)
	r.mapping(top, f.fields())
	judge{File: f, reading: &r, architecture: architecture}.all()
	inOrder(r.problems)
	inOrder(f.Warnings)
	if len(r.problems) > 0 {
		return nil, "", r.problems
	}
	locate(f.EveryProfile.Files, r.taken["everyProfile.files"])
	every := Shared{}.with(f.EveryProfile)
	for i := range f.Profiles {
		p, of := &f.Profiles[i], item("profiles", i)
		p.Where = Where{r.taken[of][0].Place, of}
		locate(p.Files, r.taken[of+".files"])
		p.Shared = every.with(p.Shared)
	}
	return f, "", nil
}

// locate gives each file of a list the place of its name, which was taken with it.
func locate(files []Placed, names []document.Value) {
	for i, v := range names {
		files[i].Where = Where{v.Place, v.Field}
	}
}

func inOrder(all document.Problems) {
	slices.SortStableFunc(all, func(a, b document.Problem) int {
		return cmp.Or(cmp.Compare(a.Place.Line, b.Place.Line), cmp.Compare(a.Place.Column, b.Place.Column))
	})
}

// otherVersion refuses a file that says it is of another version, with what it says,
// and tells that alone: it has other fields, and each of them would be a problem here.
// One that says none, or that the document has refused, may well be of this one.
func (r *reading) otherVersion(top document.Value) (string, error) {
	for _, v := range top.Inside() {
		if v.Name() == "apiVersion" && v.Kind() == document.Text && v.Text() != "" && !r.told[v.Place] {
			if err := thisVersion(v.Text()); err != nil {
				return v.Text(), document.Problems{{Place: v.Place, Field: v.Field, What: err.Error()}}
			}
			return "", nil
		}
	}
	return "", nil
}

// names gives every name of the format, which are those that a path may show. The
// fields are of a file that nobody reads, since it adds one to each of its lists.
func names(fields []field) []string {
	var all []string
	for _, one := range fields {
		inside := one.block
		if one.items != nil {
			inside = one.items()
		}
		all = append(append(all, one.name), names(inside)...)
	}
	return all
}

// with gives what a profile has inside once it has what every profile has: labels
// and ranges add up, and its own variable or file wins over the other one. Those that
// every profile has come in the order of their names, so that no profile sorts them.
func (s Shared) with(own Shared) Shared {
	return Shared{
		Labels:            slices.Concat(s.Labels, own.Labels),
		Env:               joined(s.Env, own.Env, func(v Variable) string { return v.Name }),
		Files:             joined(s.Files, own.Files, func(p Placed) string { return p.Path }),
		AllowPrivateCIDRs: slices.Concat(s.AllowPrivateCIDRs, own.AllowPrivateCIDRs),
	}
}

// joined puts each of some in its place of a list that is in the order of its names,
// over the one that has its name there. With none it gives that list itself. Many
// profiles have it then, so it has no room left, and whoever adds to his has a copy.
func joined[T any](all, some []T, name func(T) string) []T {
	if len(some) > 0 {
		all = slices.Clone(all)
	}
	for _, one := range some {
		at, is := slices.BinarySearchFunc(all, name(one), func(other T, wanted string) int { return strings.Compare(name(other), wanted) })
		if is {
			all[at] = one
		} else {
			all = slices.Insert(all, at, one)
		}
	}
	return slices.Clip(all)
}

// reading is a file while it is read.
type reading struct {
	problems document.Problems
	told     map[document.Place]bool // where the document has told something already
	// taken are the values that were read for a field, by its path. Those of a list
	// are in the order that File has them in, with none that was refused, nor any whose
	// key was.
	taken map[string][]document.Value
	// refused are the fields that have something written that was not taken, by their
	// path, so that nobody takes them for absent. A mapping is one of them when it has
	// a name that is no field, which may be one that is written wrong.
	refused map[string]bool
}

func (r *reading) refuse(place document.Place, path, what string) {
	r.problems = append(r.problems, document.Problem{Place: place, Field: path, What: what})
}

// mapping reads the fields of a mapping. What is not there is told where the
// mapping begins.
func (r *reading) mapping(at document.Value, fields []field) {
	given := map[string]document.Value{}
	for _, v := range at.Inside() {
		if _, twice := given[v.Name()]; !twice {
			given[v.Name()] = v
		}
		if slices.ContainsFunc(fields, func(f field) bool { return f.name == v.Name() }) {
			continue
		}
		r.refused[at.Field] = true
		if !r.told[v.Key] {
			r.refuse(v.Key, v.Field, "there is no such field here, and there are "+listed(fields))
		}
	}
	for _, f := range fields {
		path := strings.TrimPrefix(at.Field+"."+f.name, ".")
		if v, is := given[f.name]; is {
			r.value(v, f, path)
		} else if f.required {
			r.refuse(at.Place, path, "it is required, and it is not here")
		} else if err := absent(f); err != nil {
			r.refuse(at.Place, path, err.Error())
		}
	}
}

func listed(fields []field) string {
	var all []string
	for _, f := range fields {
		all = append(all, f.name)
	}
	return strings.Join(all, ", ")
}

// absent gives a field that is not in the file its default, or those of what it
// would have inside.
func absent(f field) error {
	if f.preset != "" {
		return f.text(f.preset)
	}
	for _, inside := range f.block {
		if err := absent(inside); err != nil {
			return err
		}
	}
	return nil
}

// value reads what is written for a field, whose path is of: it is the one of the
// list for an item. What the document told is not told again, and a mapping is still
// read then: it begins where its first key does, and that one may be what was told.
func (r *reading) value(v document.Value, f field, of string) {
	refuse := func(what string) {
		r.refused[of] = true
		r.refuse(v.Place, v.Field, what)
	}
	want, form := f.form()
	switch kind := v.Kind(); {
	case r.told[v.Place] && len(v.Inside()) == 0:
		r.refused[of] = true
	case kind == document.Nothing, kind == document.Text && v.Text() == "" && !f.empty:
		refuse("nothing is written in it")
	case kind != want:
		refuse(form)
	case f.text != nil:
		if err := f.text(v.Text()); err != nil {
			refuse(err.Error())
			return
		}
		r.taken[of] = append(r.taken[of], v)
	case f.block != nil:
		r.taken[of] = append(r.taken[of], v)
		r.mapping(v, f.block)
	default:
		r.each(v, f, of)
	}
}

// form is what a field has to be, and how a refusal says it.
func (f field) form() (document.Kind, string) {
	switch {
	case f.texts != nil, f.items != nil:
		return document.List, "it has to be a list, as in [one, another], or with a line that begins with - for each"
	case f.pairs != nil, f.block != nil:
		return document.Mapping, "it has to be a mapping, with a line under it for each name"
	}
	return document.Text, "it has to be one text"
}

// each reads a list, or a mapping whose keys the operator chooses.
func (r *reading) each(v document.Value, f field, of string) {
	inside := v.Inside()
	if len(inside) == 0 && f.required {
		r.refuse(v.Place, v.Field, "it is empty, and it needs one at least")
	}
	for _, one := range inside {
		switch {
		case f.texts != nil:
			r.value(one, field{text: f.texts}, of)
		case f.items != nil:
			r.value(one, field{block: f.items()}, one.Field)
		case f.pairs != nil:
			at := of
			if err := f.key(one.Name()); err != nil {
				at = one.Field // Its value is judged too, and is not taken for one of the field.
				if !r.told[one.Key] {
					r.refuse(one.Key, one.Field, err.Error())
				}
			}
			r.value(one, field{empty: f.empty, text: func(text string) error { return f.pairs(one.Name(), text) }}, at)
		}
	}
}
