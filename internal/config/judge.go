// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"fmt"

	"github.com/rhobuild/runpool/v2/internal/config/document"
)

// judge holds each field of a file against the others. What was refused by itself is
// in none of the lists that it reads, and what a file lacks for that reason is not
// told a second time.
type judge struct {
	*File
	*reading
	architecture string // of the machine
}

func (j judge) all() {
	j.words()
	j.offers()
	j.entries()
	j.credentials()
	j.networks()
	j.places()
	j.caches()
}

// item is the path of one of a list, as the document has it.
func item(list string, i int) string { return fmt.Sprintf("%s[%d]", list, i) }

// once gives the value of a field that has one, and whether it was taken.
func (r *reading) once(path string) (document.Value, bool) {
	if all := r.taken[path]; len(all) > 0 {
		return all[0], true
	}
	return document.Value{}, false
}

// wrong refuses a value for what another one says, and the text has the line of it.
func (r *reading) wrong(v document.Value, what string, values ...any) {
	r.refuse(v.Place, v.Field, fmt.Sprintf(what, values...))
}

// repeated refuses each value of a list whose text stands before it, there or in
// another list that is joined to it, and gives the first of each text. Of the other
// list it takes what this gave for it, so that none is read again for each profile.
func (r *reading) repeated(all []document.Value, joined map[string]document.Value) map[string]document.Value {
	first := map[string]document.Value{}
	for _, v := range all {
		other, is := joined[v.Text()]
		if !is {
			other, is = first[v.Text()]
		}
		if is {
			r.wrong(v, "line %d has it already", other.Place.Line)
			continue
		}
		first[v.Text()] = v
	}
	return first
}
