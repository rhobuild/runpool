// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package document

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"
)

// The limits of a file. A person writes it and it is read once, so none of them
// is near a real one, and each bounds what a broken one costs.
const (
	maxBytes  = 1 << 20
	maxLevels = 32
	maxValues = 20_000
)

const (
	unseen  = "a line break, a tab or a character that nobody sees stands in it"
	another = "it begins with & or *, which name another value: write the value itself, or put the text in quotes"
	typed   = "it begins with !, which gives a type: write the text alone, or put it in quotes"
	empty   = "nothing is written in it"
)

var deep = fmt.Sprintf("it goes deeper than %d levels", maxLevels)

// Read gives the mapping that a file is, or an error that is Problems. The fields
// are the names that its format has, and a path shows no other key.
//
// A file is one document of plain YAML. An anchor, an alias, a merge key and a tag
// make a value of something that is written elsewhere or not at all, and of two
// equal keys one would be lost in silence. All that is wrong is told at once,
// unless the file cannot be read further.
func Read(name string, data []byte, fields []string) (Value, error) {
	f := &file{name: name, fields: fields}
	node, mark, what := parse(data)
	if what != "" {
		return Value{}, Problems{{Place: f.place(mark.Line, mark.Column), What: what}}
	}
	top := f.value("", nil, node)
	var found form
	found.judge(top, 1)
	if len(found.problems) == 0 && top.Kind() != Mapping {
		found.add(top.Place, "", "it has to begin with a field, which has a colon and a space after its name")
	}
	if len(found.problems) > 0 {
		return Value{}, found.problems
	}
	return top, nil
}

// parse gives the one document of a file, or where it cannot be read and why.
func parse(data []byte) (*yaml.Node, yaml.Mark, string) {
	if len(data) > maxBytes {
		return nil, yaml.Mark{}, fmt.Sprintf("it has more than %d bytes", maxBytes)
	}
	if mark, what := illegible(data); what != "" {
		return nil, mark, what
	}
	var first, second yaml.Node
	loader, err := yaml.NewLoader(bytes.NewReader(data))
	if err == nil {
		err = loader.Load(&first)
	}
	switch {
	case errors.Is(err, io.EOF):
		return nil, yaml.Mark{}, empty
	case err != nil:
		mark, what := broken(err)
		return nil, mark, what
	}
	switch err := loader.Load(&second); {
	case err == nil:
		return nil, yaml.Mark{Line: second.Line, Column: second.Column}, "a second document begins here, and a file has one"
	case !errors.Is(err, io.EOF):
		mark, what := broken(err)
		return nil, mark, what
	}
	return first.Content[0], yaml.Mark{}, ""
}

// illegible finds the first character of a file that is not UTF-8 or that nobody
// sees. YAML ends a line at some that no editor shows as an end, and what comes
// after one would be a field that is not seen.
func illegible(data []byte) (yaml.Mark, string) {
	at := yaml.Mark{Line: 1, Column: 1}
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		data = data[size:]
		switch {
		case r == utf8.RuneError && size == 1:
			return at, "a character here is not UTF-8"
		case r == '\n':
			at = yaml.Mark{Line: at.Line + 1}
		case r == '\t', r == '\r' && bytes.HasPrefix(data, []byte("\n")):
		case hidden(r):
			return at, "a character here is one that nobody sees"
		}
		at.Column++
	}
	return yaml.Mark{}, ""
}

// hidden is a control character, which a tab and the end of a line are too, one of
// the two separators that Unicode adds to them, or what it says is no character.
func hidden(r rune) bool {
	return unicode.In(r, unicode.Cc, unicode.Zl, unicode.Zp, unicode.Noncharacter_Code_Point)
}

// form judges what the library accepts and a plain file does not have.
type form struct {
	values   int
	problems Problems
}

func (f *form) add(place Place, field, what string) {
	f.problems = append(f.problems, Problem{Place: place, Field: field, What: what})
}

// judge looks at a value and at all that it has inside. It gives false when the
// file is over a limit, and then nobody looks further.
func (f *form) judge(v Value, level int) bool {
	f.values++
	switch {
	case level > maxLevels:
		f.add(v.Place, v.Field, deep)
		return false
	case f.values > maxValues:
		f.add(Place{File: v.Place.File}, "", fmt.Sprintf("it has more than %d values", maxValues))
		return false
	}
	if what := unplain(v.node); what != "" {
		f.add(v.Place, v.Field, what)
	}
	lines := map[string]int{} // where each key stood first
	for _, inside := range v.Inside() {
		if inside.key != nil {
			line, twice := lines[inside.Name()]
			switch what := unplain(inside.key); {
			case what != "":
				f.add(inside.Key, inside.Field, what)
			case inside.key.Kind != yaml.ScalarNode:
				f.add(inside.Key, inside.Field, "a key has to be one text")
			case inside.key.Tag == "!!merge":
				f.add(inside.Key, inside.Field, "it is a merge key: write the fields themselves")
			case twice:
				f.add(inside.Key, inside.Field, fmt.Sprintf("it is here again, and the first is on line %d", line))
			default:
				lines[inside.Name()] = inside.Key.Line
			}
		}
		if !f.judge(inside, level+1) {
			return false
		}
	}
	return true
}

// unplain says what a key or a value has that is not of a plain file.
func unplain(n *yaml.Node) string {
	switch {
	case n.Kind == yaml.AliasNode, n.Anchor != "":
		return another
	case n.Style&yaml.TaggedStyle != 0, n.Tag == "!":
		return typed
	case strings.ContainsFunc(n.Value, hidden):
		return unseen
	}
	return ""
}
