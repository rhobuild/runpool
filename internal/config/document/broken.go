// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package document

import (
	"errors"
	"fmt"

	"go.yaml.in/yaml/v4"
)

// broken gives the place of an error of the library, and says it in words of ours.
// Its own are never passed on, so no version of it decides what a refusal shows.
// One that is not here, or that it writes in another way, is told by its place
// alone.
func broken(err error) (yaml.Mark, string) {
	var e *yaml.LoadError
	if !errors.As(err, &e) {
		return yaml.Mark{}, "it cannot be read as YAML"
	}
	switch e.ContextMsg {
	case "while increasing flow level", "while increasing indent level": // it has a limit of its own, far over ours
		return e.Mark, deep
	case "while scanning an anchor", "while scanning an alias":
		return e.ContextMark, another
	case "while scanning a tag":
		return e.ContextMark, typed
	}
	if e.Stage == yaml.ComposerStage { // an alias of nothing
		return e.Mark, another
	}
	switch e.Message {
	case "could not find expected ':'":
		return e.ContextMark, "a key begins here with no colon and space after it"
	case "mapping values are not allowed in this context":
		return e.Mark, "a colon does not go here: put a text that has one in quotes, or indent the line as those above"
	case "did not find expected key":
		return e.Mark, "a key has to stand here, in line with those above"
	case "did not find expected ',' or ']'", "did not find expected ',' or '}'":
		return e.Mark, fmt.Sprintf("a comma or the end is missing before this, in the list or mapping that begins on line %d", e.ContextMark.Line)
	case "did not find expected node content":
		return e.Mark, "a value is missing here"
	case "found unexpected end of stream":
		return e.ContextMark, "a quote opens here and is never closed"
	case "found unknown escape character":
		return e.Mark, `a \ here begins nothing: put a text that has one in single quotes`
	case "found character that cannot start any token":
		return e.Mark, "no text begins with this character: put it in quotes or, if it is a tab, indent with spaces"
	case "found a tab character where an indentation space is expected", "found a tab character that violates indentation":
		return e.Mark, "a tab stands here, and only spaces indent a line"
	case "found undefined tag handle":
		return e.Mark, typed
	}
	return e.Mark, "it cannot be read as YAML from here"
}
