// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package translate writes the configuration of this version that asks for what one of an older version
// asked for, and says what a person has to look at. This version never reads an older one by itself.
//
// Each older version has a package of its own below this one, named as its apiVersion ends, and is
// translated straight to this version. This package finds which one a file is of, and has the new file
// judged by the reader of this version.
package translate

import (
	"fmt"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/migration"
	v1 "github.com/rhobuild/runpool/v2/internal/migration/translate/v1"
)

// Translation is what a configuration of an older version becomes. The places are those of the old file,
// but for the ones of Refused.
type Translation struct {
	File    []byte            // the configuration of this version
	Look    document.Problems // what a person has to look at
	Gone    []Gone            // each field that this version does not have
	Refused error             // what this version does not take in File, by its own lines
}

// Gone is a field of the old file that this version does not have.
type Gone struct {
	Field string
	Lines []int
	Why   string
}

func (g Gone) String() string {
	return g.Field + ", line " + strings.ReplaceAll(strings.Trim(fmt.Sprint(g.Lines), "[]"), " ", ", ") + ": " + g.Why
}

// New is the name that the lines of a new file have in Refused.
const New = "the new file"

// Config translates a file, whose name is for the places, for a machine of this architecture. Its error
// is document.Problems, with all that is wrong, and then there is no translation of the rest.
func Config(name string, data []byte, architecture string) (Translation, error) {
	top, err := document.Read(name, data, v1.FieldNames())
	if err != nil {
		return Translation{}, err
	}
	var file []byte
	var look, gone document.Problems
	switch version, found := apiVersion(top); {
	case !found:
		err = document.Problems{{Place: top.Place, Field: "apiVersion", What: "it is not here, and one of 1.x has " + migration.APIVersion}}
	case version.Text() == migration.APIVersion:
		file, look, gone, err = v1.Translate(top, architecture)
	case version.Text() == config.APIVersion:
		err = document.Problems{{Place: version.Place, Field: version.Field, What: "the file is of version 2 already"}}
	default:
		err = document.Problems{{Place: version.Place, Field: version.Field, What: "one of 1.x has " + migration.APIVersion}}
	}
	if err != nil {
		return Translation{}, err
	}
	_, refused := config.Parse(New, file, architecture)
	return Translation{file, look, groupByField(gone), refused}, nil
}

// apiVersion gives what a file says of its version. One that is no text says none.
func apiVersion(top document.Value) (version document.Value, found bool) {
	for _, v := range top.Inside() {
		if v.Name() == "apiVersion" && v.Kind() == document.Text {
			return v, true
		}
	}
	return document.Value{}, false
}

// groupByField has one entry for each field, with all its lines, in the order of the first of them.
func groupByField(gone document.Problems) (all []Gone) {
	at := map[string]int{}
	for _, p := range gone {
		i, is := at[p.Field]
		if !is {
			i = len(all)
			at[p.Field], all = i, append(all, Gone{Field: p.Field, Why: p.What})
		}
		all[i].Lines = append(all[i].Lines, p.Place.Line)
	}
	return all
}
