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

// Result is what a configuration of an older version becomes. The places are those of the old file, but
// for the ones of ValidationErr.
type Result struct {
	File          []byte            // the configuration of this version
	Notices       document.Problems // what a person has to look at
	Removed       []RemovedField    // each field that this version does not have
	ValidationErr error             // what this version does not take in File, by its own lines
}

// RemovedField is a field of the old file that this version does not have.
type RemovedField struct {
	Path   string // with no number of an item, as tiers[].parallelism
	Lines  []int
	Reason string
}

func (f RemovedField) String() string {
	return f.Path + ", line " + strings.ReplaceAll(strings.Trim(fmt.Sprint(f.Lines), "[]"), " ", ", ") + ": " + f.Reason
}

// newFileName is what ValidationErr calls the new file, which has no name yet.
const newFileName = "the new file"

// Config translates a file, whose name is for the places, for a machine of this architecture. Its error
// is document.Problems, with all that is wrong, and then there is no translation of the rest.
func Config(name string, data []byte, architecture string) (Result, error) {
	top, err := document.Read(name, data, v1.FieldNames())
	if err != nil {
		return Result{}, err
	}
	var file []byte
	var notices, removed document.Problems
	switch version, found := apiVersion(top); {
	case !found:
		err = document.Problems{{Place: top.Place, Field: "apiVersion", What: "it is not here, and one of 1.x has " + migration.APIVersionV1}}
	case version.Text() == migration.APIVersionV1:
		file, notices, removed, err = v1.Translate(top, architecture)
	case version.Text() == config.APIVersion:
		err = document.Problems{{Place: version.Place, Field: version.Field, What: "the file is of version 2 already"}}
	default:
		err = document.Problems{{Place: version.Place, Field: version.Field, What: "one of 1.x has " + migration.APIVersionV1}}
	}
	if err != nil {
		return Result{}, err
	}
	_, invalid := config.Parse(newFileName, file, architecture)
	return Result{File: file, Notices: notices, Removed: groupByField(removed), ValidationErr: invalid}, nil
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
func groupByField(removed document.Problems) (fields []RemovedField) {
	indexes := map[string]int{}
	for _, p := range removed {
		i, is := indexes[p.Field]
		if !is {
			i = len(fields)
			indexes[p.Field], fields = i, append(fields, RemovedField{Path: p.Field, Reason: p.What})
		}
		fields[i].Lines = append(fields[i].Lines, p.Place.Line)
	}
	return fields
}
