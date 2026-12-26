// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	documentValues = "internal/config/document/document.go"
	documentRead   = "internal/config/document/read.go"
	documentBroken = "internal/config/document/broken.go"
)

func init() { List = append(List, documents...) }

// documents is what would leave an operator without the line of an error, take a
// file for another one than he sees, or show him, and his log, what is in it.
var documents = []Fault{
	{
		Name: "a key is placed where its value begins",
		File: documentValues,
		Old:  "v.Key = f.place(key.Line, key.Column)",
		New:  "v.Key = v.Place",
		Test: "TestEachValueHasItsPlace",
	},
	{
		Name: "a text that says null in quotes is nothing",
		File: documentValues,
		Old:  `v.node.Tag == "!!null":`,
		New:  `v.node.Value == "" || v.node.Value == "null":`,
		Test: "TestNothingIsNotAnEmptyText",
	},
	{
		Name: "null is a text",
		File: documentValues,
		Old:  `v.node.Tag == "!!null":`,
		New:  `v.node.Value == "":`,
		Test: "TestNothingIsNotAnEmptyText",
	},
	{
		Name: "a path shows a key that the format does not have",
		File: documentValues,
		Old:  `return "?"`,
		New:  "return key",
		Test: "TestNoRefusalRepeatsTheFile",
	},
	{
		Name: "an error of the library is told in its own words",
		File: documentBroken,
		Old:  `"it cannot be read as YAML from here"`,
		New:  "e.Message",
		Test: "TestAnErrorWithNoWordsHereHasItsPlace",
	},
	{
		Name: "an alias of nothing is told by its name",
		File: documentBroken,
		Old:  "return e.Mark, another",
		New:  "return e.Mark, e.Message",
		Test: "TestNoRefusalRepeatsTheFile",
	},
	{
		Name: "a broken file has no line",
		File: documentBroken,
		Old:  `return e.Mark, "a key has to stand here, in line with those above"`,
		New:  `return yaml.Mark{}, "a key has to stand here, in line with those above"`,
		Test: "TestABrokenFileNamesItsLine/another_indent",
	},
	{
		Name: "a quote that is never closed is told at the end of the file",
		File: documentBroken,
		Old:  `return e.ContextMark, "a quote opens`,
		New:  `return e.Mark, "a quote opens`,
		Test: "TestABrokenFileNamesItsLine/an_open_quote",
	},
	{
		Name: "the limit of the library is told as a file that is broken",
		File: documentBroken,
		Old:  `case "while increasing flow level", "while increasing indent level":`,
		New:  `case "while increasing indent level":`,
		Test: "TestAFileHasLimits/the_library's",
	},
	{
		Name: "a file has no limit of bytes",
		File: documentRead,
		Old:  "len(data) > maxBytes",
		New:  "false",
		Test: "TestAFileHasLimits/bytes",
	},
	{
		Name: "a file has no limit of levels",
		File: documentRead,
		Old:  "level > maxLevels:",
		New:  "false:",
		Test: "TestAFileHasLimits/levels",
	},
	{
		Name: "a file has no limit of values",
		File: documentRead,
		Old:  "f.values > maxValues:",
		New:  "false:",
		Test: "TestAFileHasLimits/values",
	},
	{
		Name: "an anchor is accepted",
		File: documentRead,
		Old:  `case n.Kind == yaml.AliasNode, n.Anchor != "":`,
		New:  "case n.Kind == yaml.AliasNode:",
		Test: "TestOnlyPlainYAML/an_anchor",
	},
	{
		Name: "an alias is read as the name that it has",
		File: documentRead,
		Old:  `case n.Kind == yaml.AliasNode, n.Anchor != "":`,
		New:  `case n.Anchor != "":`,
		Test: "TestOnlyPlainYAML/an_alias",
	},
	{
		Name: "a tag is accepted",
		File: documentRead,
		Old:  `case n.Style&yaml.TaggedStyle != 0, n.Tag == "!":`,
		New:  `case n.Tag == "!":`,
		Test: "TestOnlyPlainYAML/a_tag",
	},
	{
		Name: "a tag with no name is accepted",
		File: documentRead,
		Old:  `case n.Style&yaml.TaggedStyle != 0, n.Tag == "!":`,
		New:  "case n.Style&yaml.TaggedStyle != 0:",
		Test: "TestOnlyPlainYAML/a_tag_with_no_name",
	},
	{
		Name: "a merge key is a field like any other",
		File: documentRead,
		Old:  `case inside.key.Tag == "!!merge":`,
		New:  "case false:",
		Test: "TestOnlyPlainYAML/a_merge_key",
	},
	{
		Name: "a list may be a key",
		File: documentRead,
		Old:  "case inside.key.Kind != yaml.ScalarNode:",
		New:  "case false:",
		Test: "TestOnlyPlainYAML/a_list_as_a_key",
	},
	{
		Name: "a second document is passed over in silence",
		File: documentRead,
		Old:  `return nil, yaml.Mark{Line: second.Line, Column: second.Column}, "a second document begins here, and a file has one"`,
		New:  `return first.Content[0], yaml.Mark{}, ""`,
		Test: "TestOnlyPlainYAML/a_second_document",
	},
	{
		Name: "a file that is not UTF-8 is read",
		File: documentRead,
		Old:  "case r == utf8.RuneError && size == 1:",
		New:  "case false:",
		Test: "TestOnlyPlainYAML/UTF-16",
	},
	{
		Name: "a field stands after an end of line that no editor shows",
		File: documentRead,
		Old:  "unicode.Cc, unicode.Zl, unicode.Zp,",
		New:  "unicode.Cc,",
		Test: "TestOnlyPlainYAML/an_end_of_line_that_no_editor_shows",
	},
	{
		Name: "what is no character is told by the library, with no line",
		File: documentRead,
		Old:  ", unicode.Noncharacter_Code_Point)",
		New:  ")",
		Test: "TestOnlyPlainYAML/what_is_no_character",
	},
	{
		Name: "a control character enters by its number",
		File: documentRead,
		Old:  "case strings.ContainsFunc(n.Value, hidden):",
		New:  `case strings.ContainsAny(n.Value, "\n"):`,
		Test: "TestOnlyPlainYAML/a_control_character_by_its_number",
	},
	{
		Name: "of two equal keys the last one wins in silence",
		File: documentRead,
		Old:  "case twice:",
		New:  "case twice && line == 0:",
		Test: "TestAKeyStandsOnce",
	},
	{
		Name: "a file with no field is a configuration",
		File: documentRead,
		Old:  "len(found.problems) == 0 && top.Kind() != Mapping",
		New:  "false",
		Test: "TestAFileBeginsWithAField",
	},
	{
		Name: "a file is corrected one error at a time",
		File: documentRead,
		Old:  "f.problems = append(f.problems, Problem{Place: place, Field: field, What: what})",
		New:  "f.problems = append(f.problems, Problem{Place: place, Field: field, What: what})[:1]",
		Test: "TestFiveErrorsNameFivePlaces",
	},
}
