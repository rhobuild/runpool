// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const scalarFile = "internal/config/scalar/scalar.go"

func init() { List = append(List, scalars...) }

// scalars is what would give a job, or the machine beside it, another amount than
// the one that its operator reads in the file.
var scalars = []Fault{
	{
		Name: "4G is read as 4GiB",
		File: scalarFile,
		Old:  "units[m[2]]",
		New:  `units[strings.ToUpper(m[2][:1])+"iB"]`,
		Test: "TestASizeHasOneUnit",
	},
	{
		Name: "a size with no unit is a number of bytes",
		File: scalarFile,
		Old:  "sizeForm.FindStringSubmatch(text)",
		New:  "sizeForm.FindStringSubmatch(regexp.MustCompile(`^([0-9]+)$`).ReplaceAllString(text, `${1}B`))",
		Test: "TestASizeHasOneUnit",
	},
	{
		Name: "a fraction of a byte is dropped in silence",
		File: scalarFile,
		Old:  "sizeForm.FindStringSubmatch(text)",
		New:  "sizeForm.FindStringSubmatch(regexp.MustCompile(`[.][0-9]+`).ReplaceAllString(text, ``))",
		Test: "TestNoByteIsRounded",
	},
	{
		Name: "a size over what an int64 holds is a small one",
		File: scalarFile,
		Old:  "err != nil || n > int64(mostSize/unit)",
		New:  "err != nil || Size(n)*unit > mostSize",
		Test: "TestNothingPassesItsLimit/size",
	},
	{
		Name: "a tenth of a processor is the float that is nearest to it",
		File: scalarFile,
		Old:  "return Processors(n), nil",
		New: `f, err := strconv.ParseFloat(text, 64)
	return Processors(f * 1e9), err`,
		Test: "TestProcessorsAreExact",
	},
	{
		Name: "a number of processors has no limit",
		File: scalarFile,
		Old:  "err != nil || Processors(n) > mostProcessors",
		New:  "err != nil",
		Test: "TestNothingPassesItsLimit/processors",
	},
	{
		Name: "a time is any that Go reads",
		File: scalarFile,
		Old:  `text == "" || !timeForm.MatchString(text)`,
		New:  `text == ""`,
		Test: "TestATimeSaysItsUnits",
	},
	{
		Name: "a time that says nothing is told as too long",
		File: scalarFile,
		Old:  `text == "" || !timeForm.MatchString(text)`,
		New:  "!timeForm.MatchString(text)",
		Test: "TestATimeSaysItsUnits",
	},
	{
		Name: "a time has no limit",
		File: scalarFile,
		Old:  "err != nil || d > mostTime",
		New:  "err != nil",
		Test: "TestNothingPassesItsLimit/time",
	},
	{
		Name: "010 is counted by eight, and 1_000 has a separator",
		File: scalarFile,
		Old: `	if !wholeForm.MatchString(text) {
		return 0, refusal(text, errWhole)
	}
	n, err := strconv.ParseInt(text, 10, 64)`,
		New:  "	n, err := strconv.ParseInt(text, 0, 64)",
		Test: "TestAWholeNumberIsItsDigits",
	},
	{
		Name: "a whole number has no limit",
		File: scalarFile,
		Old:  "err != nil || n > mostWhole",
		New:  "err != nil",
		Test: "TestNothingPassesItsLimit/whole",
	},
	{
		Name: "yes is read as no",
		File: scalarFile,
		Old: `	if text != "true" && text != "false" {
		return false, notASCII(text, errBool)
	}
`,
		New:  "",
		Test: "TestYesIsTrueAlone",
	},
	{
		Name: "a zero passes where it means nothing",
		File: scalarFile,
		Old:  "err == nil && n <= 0",
		New:  "err == nil && n < 0",
		Test: "TestAZeroIsRefusedWhereItMeansNothing",
	},
	{
		Name: "a number below zero is told as one with a wrong form",
		File: scalarFile,
		Old:  "negative.MatchString(text)",
		New:  "false",
		Test: "TestAWholeNumberIsItsDigits",
	},
	{
		Name: "a word that begins with a line is told as a number below zero",
		File: scalarFile,
		Old:  "negative.MatchString(text)",
		New:  `strings.HasPrefix(text, "-")`,
		Test: "TestAWholeNumberIsItsDigits",
	},
	{
		Name: "a size that seems to be right is told as one with a wrong form",
		File: scalarFile,
		Old:  "r > unicode.MaxASCII",
		New:  "r > unicode.MaxRune",
		Test: "TestASizeHasOneUnit",
	},
	{
		Name: "a 0 before a number is told as a wrong form",
		File: scalarFile,
		Old:  "zeroFirst.MatchString(text)",
		New:  "false",
		Test: "TestATimeSaysItsUnits",
	},
	{
		Name: "a refusal repeats a text that may be a secret",
		File: scalarFile,
		Old:  "return form",
		New:  `return fmt.Errorf("%q: %w", text, form)`,
		Test: "TestNoRefusalRepeatsItsText",
	},
}
