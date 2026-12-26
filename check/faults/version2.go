// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	version2Table  = "internal/config/version2/fields.go"
	version2Reader = "internal/config/version2/read.go"
)

func init() { List = append(List, fieldsOfVersion2...) }

// fieldsOfVersion2 is what would run a machine by another configuration than the
// one that its operator wrote, or tell less of what is wrong in it.
var fieldsOfVersion2 = []Fault{
	{
		Name: "a zero is taken for a field that is not there",
		File: version2Reader,
		Old:  "f.text(v.Text())",
		New:  `f.text(cmp.Or(map[string]string{"0h": f.preset}[v.Text()], v.Text()))`,
		Test: "TestAZeroIsAZero",
	},
	{
		Name: "a profile may have no processor",
		File: version2Table,
		Old:  "scalar.Positive(scalar.ParseProcessors)",
		New:  "scalar.ParseProcessors",
		Test: "TestAZeroIsAZero",
	},
	{
		Name: "a field goes to the place of another",
		File: version2Table,
		Old:  "&f.History.MaxAge",
		New:  "&f.CacheVolumes.UnusedFor",
		Test: "TestEachFieldGoesToItsPlace",
	},
	{
		Name: "a field enters that no test reads",
		File: version2Table,
		Old:  `{name: "labels", texts: add(&s.Labels, asWritten)},`,
		New: `{name: "labels", texts: add(&s.Labels, asWritten)},
		{name: "note", text: put(new(string), asWritten)},`,
		Test: "TestTheTestsHaveEveryField",
	},
	{
		Name: "a default changes and nobody is told",
		File: version2Table,
		Old:  `preset: "8h"`,
		New:  `preset: "6h"`,
		Test: "TestAnAbsentFieldHasItsDefault",
	},
	{
		Name: "what every profile has wins over what one has",
		File: version2Reader,
		Old:  "f.EveryProfile.with(f.Profiles[i].Shared)",
		New:  "f.Profiles[i].with(f.EveryProfile)",
		Test: "TestEachFieldGoesToItsPlace",
	},
	{
		Name: "a field with nothing written has its default",
		File: version2Reader,
		Old:  `r.refuse(v.Place, v.Field, "nothing is written in it")`,
		New:  "_ = absent(f)",
		Test: "TestNothingWrittenIsRefused",
	},
	{
		Name: "a variable has to say something",
		File: version2Table,
		Old:  "empty: true, pairs:",
		New:  "pairs:",
		Test: "TestNothingWrittenIsRefused",
	},
	{
		Name: "a target may have no profile",
		File: version2Reader,
		Old:  "len(inside) == 0 && f.required",
		New:  "len(inside) == 0 && f.items != nil",
		Test: "TestNothingWrittenIsRefused",
	},
	{
		Name: "a field with a wrong name is dropped in silence",
		File: version2Reader,
		Old:  `r.refuse(v.Key, v.Field, "there is no such field here, and there are "+listed(fields))`,
		New:  "_ = listed",
		Test: "TestSixErrorsNameSixPlaces",
	},
	{
		Name: "a mapping that is not there needs nothing",
		File: version2Reader,
		Old:  "} else if f.required {",
		New:  "} else if f.required && f.block == nil {",
		Test: "TestAFieldIsRequiredWhereItsMappingIs",
	},
	{
		Name: "an App of GitHub needs no installation",
		File: version2Table,
		Old:  `{name: "installationID", required: true,`,
		New:  `{name: "installationID",`,
		Test: "TestEachRequiredFieldIsAskedFor",
	},
	{
		Name: "a profile needs no processors",
		File: version2Table,
		Old:  `{name: "cpu", required: true, text: put(&p.CPU,`,
		New:  `{name: "cpu", text: put(&p.CPU,`,
		Test: "TestEachRequiredFieldIsAskedFor",
	},
	{
		Name: "a label may say nothing",
		File: version2Reader,
		Old:  "field{text: f.texts}",
		New:  "field{text: f.texts, empty: true}",
		Test: "TestNothingWrittenIsRefused",
	},
	{
		Name: "the problems of one line are in the order of the table",
		File: version2Reader,
		Old:  "cmp.Compare(a.Place.Column, b.Place.Column)",
		New:  "0",
		Test: "TestTheProblemsOfOneLineAreInItsOrder",
	},
	{
		Name: "the problems are in the order of the table",
		File: version2Reader,
		Old:  "cmp.Compare(a.Place.Line, b.Place.Line)",
		New:  "0",
		Test: "TestSixErrorsNameSixPlaces",
	},
	{
		Name: "a wrong form hides what the fields have",
		File: version2Reader,
		Old:  "err != nil && !errors.As(err, &r.problems)",
		New:  "err != nil && (errors.As(err, &r.problems) || true)",
		Test: "TestSixErrorsNameSixPlaces",
	},
	{
		Name: "one thing is told twice",
		File: version2Reader,
		Old:  "r.told[p.Place] = true",
		New:  "_ = p",
		Test: "TestWhatTheDocumentTellsIsToldOnce",
	},
	{
		Name: "the last of two equal keys is read",
		File: version2Reader,
		Old:  "; !twice {",
		New:  "; !twice || true {",
		Test: "TestWhatTheDocumentTellsIsToldOnce",
	},
	{
		Name: "a mapping with a wrong mark hides what it has inside",
		File: version2Reader,
		Old:  " && len(v.Inside()) == 0:",
		New:  ":",
		Test: "TestWhatTheDocumentTellsIsToldOnce",
	},
	{
		Name: "each field of another version is told",
		File: version2Reader,
		Old:  `v.Name() == "apiVersion"`,
		New:  `v.Name() == "version"`,
		Test: "TestAnotherVersionIsToldAlone",
	},
	{
		Name: "this version with a character that nobody sees is another one",
		File: version2Reader,
		Old:  " && !r.told[v.Place] {",
		New:  " {",
		Test: "TestAnotherVersionIsToldAlone",
	},
	{
		Name: "a version that says nothing is another one",
		File: version2Reader,
		Old:  ` && v.Text() != ""`,
		New:  "",
		Test: "TestAnotherVersionIsToldAlone",
	},
	{
		Name: "a text stands where a mapping has to",
		File: version2Reader,
		Old:  "case kind != want:",
		New:  "case kind != want && kind != document.Text:",
		Test: "TestEachFieldHasItsForm",
	},
	{
		Name: "a range of IPv6 is taken",
		File: version2Table,
		Old:  "err != nil || !one.Addr().Is4()",
		New:  "err != nil",
		Test: "TestEachFieldHasItsForm",
	},
	{
		Name: "a range is not the one that was written",
		File: version2Table,
		Old:  "one != one.Masked()",
		New:  "!one.IsValid()",
		Test: "TestEachFieldHasItsForm",
	},
	{
		Name: "a refusal of a word repeats what was written",
		File: version2Table,
		Old:  `errors.New("it has to be " + strings.Join(words, " or "))`,
		New:  `errors.New(text + " is not " + strings.Join(words, " or "))`,
		Test: "TestNoProblemRepeatsTheFile",
	},
	{
		Name: "a problem has no place",
		File: version2Reader,
		Old:  `r.refuse(at.Place, path, "it is required, and it is not here")`,
		New:  `r.refuse(document.Place{}, path, "it is required, and it is not here")`,
		Test: "FuzzParse",
	},
	{
		Name: "a list that may be absent may not be empty",
		File: version2Reader,
		Old:  "len(inside) == 0 && f.required",
		New:  "len(inside) == 0",
		Test: "TestTheExamplesLoad",
	},
	{
		Name: "a field enters, and no example shows it",
		File: version2Table,
		Old:  `{name: "image", text: put(&p.Image, asWritten)},`,
		New: `{name: "image", text: put(&p.Image, asWritten)},
		{name: "disk", text: put(new(string), asWritten)},`,
		Test: "TestTheExamplesLoad",
	},
}
