// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/config/document"
)

// Parse reads a configuration. The name is the one of its file, for the places.
// Its error is document.Problems, with all that is wrong in the order of the file.
func Parse(name string, data []byte) (*File, error) {
	r := reading{told: map[document.Place]bool{}}
	top, err := document.Read(name, data, names(new(File).fields()))
	if err != nil && !errors.As(err, &r.problems) {
		return nil, err
	}
	if top.Kind() != document.Mapping { // nothing of it can be read
		return nil, r.problems
	}
	for _, p := range r.problems {
		r.told[p.Place] = true
	}
	if other := r.otherVersion(top); other != nil {
		return nil, other
	}
	f := new(File)
	r.mapping(top, f.fields())
	if len(r.problems) > 0 {
		slices.SortStableFunc(r.problems, func(a, b document.Problem) int {
			return cmp.Or(cmp.Compare(a.Place.Line, b.Place.Line), cmp.Compare(a.Place.Column, b.Place.Column))
		})
		return nil, r.problems
	}
	for i := range f.Profiles {
		f.Profiles[i].Shared = f.EveryProfile.with(f.Profiles[i].Shared)
	}
	return f, nil
}

// otherVersion refuses a file that says it is of another version, and tells that
// alone: it has other fields, and each of them would be a problem here. One that
// says none, or that the document has refused, may well be of this one.
func (r *reading) otherVersion(top document.Value) error {
	for _, v := range top.Inside() {
		if v.Name() == "apiVersion" && v.Kind() == document.Text && v.Text() != "" && !r.told[v.Place] {
			if err := thisVersion(v.Text()); err != nil {
				return document.Problems{{Place: v.Place, Field: v.Field, What: err.Error()}}
			}
			return nil
		}
	}
	return nil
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
// and ranges add up, and its own variable or file wins over the other one.
func (s Shared) with(own Shared) Shared {
	return Shared{
		Labels:            slices.Concat(s.Labels, own.Labels),
		Env:               lastOf(slices.Concat(s.Env, own.Env), func(v Variable) string { return v.Name }),
		Files:             lastOf(slices.Concat(s.Files, own.Files), func(p Placed) string { return p.Path }),
		AllowPrivateCIDRs: slices.Concat(s.AllowPrivateCIDRs, own.AllowPrivateCIDRs),
	}
}

// lastOf keeps the last one of each name, in the order of the names.
func lastOf[T any](all []T, name func(T) string) []T {
	last := map[string]T{}
	for _, one := range all {
		last[name(one)] = one
	}
	return slices.SortedFunc(maps.Values(last), func(a, b T) int { return strings.Compare(name(a), name(b)) })
}

// reading is a file while it is read.
type reading struct {
	problems document.Problems
	told     map[document.Place]bool // where the document has told something already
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
		if !slices.ContainsFunc(fields, func(f field) bool { return f.name == v.Name() }) && !r.told[v.Key] {
			r.refuse(v.Key, v.Field, "there is no such field here, and there are "+listed(fields))
		}
	}
	for _, f := range fields {
		path := strings.TrimPrefix(at.Field+"."+f.name, ".")
		if v, is := given[f.name]; is {
			r.value(v, f)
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

// value reads what a field says. What the document told is not told again, and a
// mapping is still read then: it begins where its first key does, and that one may
// be what was told.
func (r *reading) value(v document.Value, f field) {
	want, form := f.form()
	switch kind := v.Kind(); {
	case r.told[v.Place] && len(v.Inside()) == 0:
	case kind == document.Nothing, kind == document.Text && v.Text() == "" && !f.empty:
		r.refuse(v.Place, v.Field, "nothing is written in it")
	case kind != want:
		r.refuse(v.Place, v.Field, form)
	case f.text != nil:
		if err := f.text(v.Text()); err != nil {
			r.refuse(v.Place, v.Field, err.Error())
		}
	case f.block != nil:
		r.mapping(v, f.block)
	default:
		r.each(v, f)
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
func (r *reading) each(v document.Value, f field) {
	inside := v.Inside()
	if len(inside) == 0 && f.required {
		r.refuse(v.Place, v.Field, "it is empty, and it needs one at least")
	}
	for _, one := range inside {
		switch {
		case f.texts != nil:
			r.value(one, field{text: f.texts})
		case f.items != nil:
			r.value(one, field{block: f.items()})
		case f.pairs != nil:
			r.value(one, field{empty: f.empty, text: func(text string) error { return f.pairs(one.Name(), text) }})
		}
	}
}
