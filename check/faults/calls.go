// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	itsTests  = "check/tests.go"
	itsStream = "check/stream.go"
	asAsked   = "TestTheTestsRunWhereTheyAreAskedTo"
	asItsTest = "TestAFaultIsJudgedWhereItsTestRuns"
)

func init() { List = append(List, calls...) }

// calls is what would judge the tests of one call as those of another: by its
// time, with its flags, or with what may skip in it.
var calls = []Fault{
	{
		Name: "a check that needs more time than others is cut by the limit of another one",
		File: "check/main.go",
		Old:  "longest = max(longest, c.limit)",
		New:  "longest = c.limit",
		Test: "TestACallEndsByItsLimit",
	},
	{
		Name: "a call that may take longer is told slow by the time of the others",
		File: "check/report.go",
		Old:  "took > r.limit/2",
		New:  "took > callLimit/2",
		Test: "TestASlowCallSaysSo",
	},
	{
		Name: "a test that skips where nothing waits is no part that is left",
		File: itsStream,
		Old:  `if waiting[in.folder] == "" {`,
		New:  `if anywhere.waiting[in.folder] == "" {`,
		Test: asAsked,
	},
	{
		Name: "a test that skips where nothing waits is said to wait for another call",
		File: itsStream,
		Old:  `one.name != "" && waiting[folder] != "" {`,
		New:  `one.name != "" && anywhere.waiting[folder] != "" {`,
		Test: asAsked,
	},
	{
		Name: "a test that a tag brings never runs, and nothing says so",
		File: itsTests,
		Old:  `return !strings.HasPrefix(flag, "-tags=")`,
		New:  `return true`,
		Test: "TestATagSaysWhichTestsThereAre",
	},
	{
		Name: "the tests are listed in another environment than the one that they run in",
		File: itsTests,
		Old:  "t.packages(ctx, w.environment, args...)",
		New:  "t.packages(ctx, nil, args...)",
		Test: "TestATagSaysWhichTestsThereAre",
	},
	{
		Name: "the tests are not built as their call asks",
		File: itsTests,
		Old:  `"-vet=off"}, w.flags,`,
		New:  `"-vet=off"}, anywhere.flags,`,
		Test: asAsked,
	},
	{
		Name: "the tests find no engine where their call says that there is one",
		File: itsTests,
		Old:  "slices.Concat(offline, w.environment)",
		New:  "slices.Concat(offline, anywhere.environment)",
		Test: asAsked,
	},
	{
		Name: "the tests of a package that needs more time are cut by the limit of others",
		File: itsTests,
		Old:  `"-timeout=" + w.whole.String()`,
		New:  `"-timeout=" + anywhere.whole.String()`,
		Test: asAsked,
	},
	{
		Name: "the faults of the list are judged where no test of theirs runs",
		File: judged,
		Old:  "refused(ctx, t, here, anywhere)",
		New:  "refused(ctx, t, here, where{whole: anywhere.whole, each: anywhere.each})",
		Test: "TestTheListIsJudgedWhereTheTestsRun",
	},
	{
		Name: "a fault is not built with the flags of its test",
		File: judged,
		Old:  `"-vet=off"}, w.flags,`,
		New:  `"-vet=off"}, anywhere.flags,`,
		Test: asItsTest,
	},
	{
		Name: "a fault is not built in the environment of its test",
		File: judged,
		Old:  `slices.Concat(offline, w.environment), "go"`,
		New:  `offline, "go"`,
		Test: asItsTest,
	},
	{
		Name: "the tests with no fault are cut by the limit of one with its fault",
		File: judged,
		Old:  `run("", w.whole, pattern)`,
		New:  `run("", w.each, pattern)`,
		Test: asItsTest,
	},
	{
		Name: "a test that hangs with its fault takes the time of a whole package",
		File: judged,
		Old:  "run(strconv.Itoa(p.number), w.each,",
		New:  "run(strconv.Itoa(p.number), w.whole,",
		Test: asItsTest,
	},
}
