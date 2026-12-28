// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package document reads a file of YAML as what it says and where it says it. A
// file that is decoded into a structure loses both: a field that is absent is the
// same as a zero there, and few errors know their line.
//
// A person may write a secret in a field that is not for one. So nothing that this
// package says of a file repeats a text of it: a problem has its place, the path
// of its field and what is wrong. Whoever needs a text asks its value for it.
package document

import (
	"fmt"
	"slices"

	"go.yaml.in/yaml/v4"
)

// Value is one thing that a file says. What prints it shows its places and its
// path, with any verb: its text and its key do not show.
type Value struct {
	// Place is where it begins, and Key where its key does. An item of a list has
	// no key, and there the two are the same.
	Place, Key Place
	// Field is its path, as profiles[2].memory. A key that the format does not have
	// is a question mark in it.
	Field string

	*written
}

// written is what a value was read from. fmt follows the first address of what it
// prints when a verb does not fit, as %s here, and the node is behind a second one.
type written struct {
	file      *file
	key, node *yaml.Node
}

// Kind is the form of a value.
type Kind string

const (
	Mapping Kind = "mapping"
	List    Kind = "list"
	// Text is a number and a yes too. What was written counts, and never what YAML
	// makes of it: 1_000, 0x10 and 1.9 are here as they stand in the file.
	Text Kind = "text"
	// Nothing is a key with no value, null or ~. A text of any of those is in quotes,
	// and so is an empty one. A value that was not read is this too.
	Nothing Kind = "nothing"
)

// Kind says which form the value has.
func (v Value) Kind() Kind {
	switch {
	case v.written == nil:
		return Nothing
	case v.node.Kind == yaml.MappingNode:
		return Mapping
	case v.node.Kind == yaml.SequenceNode:
		return List
	case v.node.Tag == "!!null":
		return Nothing
	}
	return Text
}

// Text is what was written, without its quotes. It may be a secret.
func (v Value) Text() string { return v.node.Value }

// Name is the key of the value, whatever it is, and is empty in a list. It may be
// a secret as well.
func (v Value) Name() string {
	if v.key == nil {
		return ""
	}
	return v.key.Value
}

// Inside gives what a mapping or a list has, in the order of the file.
func (v Value) Inside() []Value {
	var inside []Value
	switch v.Kind() {
	case Mapping:
		for pair := range slices.Chunk(v.node.Content, 2) {
			path := v.file.shown(pair[0].Value)
			if v.Field != "" {
				path = v.Field + "." + path
			}
			inside = append(inside, v.file.value(path, pair[0], pair[1]))
		}
	case List:
		for i, item := range v.node.Content {
			inside = append(inside, v.file.value(fmt.Sprintf("%s[%d]", v.Field, i), nil, item))
		}
	case Text, Nothing:
	}
	return inside
}

// file is what the values of one file share.
type file struct {
	name   string
	fields []string // the names that its format has
	lines  int
	end    int // the column that follows the last line
}

func (f *file) value(path string, key, node *yaml.Node) Value {
	v := Value{Place: f.place(node.Line, node.Column), Field: path, written: &written{file: f, key: key, node: node}}
	v.Key = v.Place
	if key != nil {
		v.Key = f.place(key.Line, key.Column)
	}
	return v
}

// place holds what the library says to the file, since a person goes there. When the
// last line has no line break, the library has the end of the file on one after it.
func (f *file) place(line, column int) Place {
	if line > f.lines {
		line, column = f.lines, f.end
	}
	return Place{File: f.name, Line: line, Column: column}
}

// shown is a key as a path has it.
func (f *file) shown(key string) string {
	if slices.Contains(f.fields, key) {
		return key
	}
	return "?"
}
