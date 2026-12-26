// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	judged = "check/faults.go"
	ways   = "TestEachWayInWhichAFaultPasses"
	cut    = "TestAListThatIsCutIsNotJudged/"
	system = "TestAFaultOfAnotherSystemWaits"
)

func init() { List = append(List, itself...) }

// itself is what would let this command say that a tree holds when it does not.
var itself = []Fault{
	{
		Name: "two packages of one name are compiled in one call, which go refuses",
		File: judged,
		Old:  "strconv.Itoa(before[path.Base(in)])",
		New:  `"0"`,
		Test: "TestTwoPackagesOfOneNameAreJudged/both_compile",
	},
	{
		Name: "a fault that does not compile is not named when another package of that name fails too",
		File: judged,
		Old:  "	if told != nil {\n",
		New:  "	if unknown == nil {\n",
		Test: "TestTwoPackagesOfOneNameAreJudged/nor_does_the_other_test",
	},
	{
		Name: "a check that hangs is lost with the machine of its job",
		File: "check/main.go",
		Old:  `context.WithTimeoutCause(ctx, limit, fmt.Errorf("the limit of %s ended", limit))`,
		New:  "context.WithCancel(ctx)",
		Test: "TestACallEndsByItsLimit",
	},
	{
		Name: "a call that comes near its limit says nothing until it fails",
		File: "check/report.go",
		Old:  "took > r.limit/2",
		New:  "took > r.limit",
		Test: "TestASlowCallSaysSo",
	},
	{
		Name: "a slow call is told in the log alone, which nobody opens when it holds",
		File: "check/report.go",
		Old:  "		if r.github {\n			r.line(\"::warning",
		New:  "		if r.github && ended != holds {\n			r.line(\"::warning",
		Test: "TestASlowCallSaysSo",
	},
	{
		Name: "a download that hangs has no second try",
		File: "check/modules.go",
		Old:  `context.WithTimeoutCause(ctx, tryLimit, fmt.Errorf("the limit of %s ended", tryLimit))`,
		New:  "context.WithCancel(ctx)",
		Test: "TestADownloadThatHangsIsTriedAgain",
	},
	{
		Name: "a fault that its test does not refuse is not told",
		File: judged,
		Old:  `		return "passes with it"`,
		New:  `		return ""`,
		Test: ways,
	},
	{
		Name: "a test that had no turn is told as one that is gone",
		File: judged,
		Old:  "if !finished.MatchString(o.stdout) {",
		New:  "if false {",
		Test: "TestTestsThatBreakOffAreNotTakenForTestsThatAreGone",
	},
	{
		Name: "a test whose parent ended before it is told as one that is gone",
		File: judged,
		Old:  `return word == "PASS"`,
		New:  "return true",
		Test: "TestATestWhoseParentEndedFirstIsNotGone",
	},
	{
		Name: "what a test prints is taken for the word with which it ended",
		File: judged,
		Old:  "`\\x16\\s*--- (PASS",
		New:  "`\\s*--- (PASS",
		Test: "TestATestWhoseParentEndedFirstIsNotGone",
	},
	{
		Name: "the panic that broke the tests off is told in the middle of a line",
		File: judged,
		Old:  `strings.TrimSpace(o.stdout)+"\n"+o.stderr`,
		New:  "o.stdout+o.stderr",
		Test: "TestTestsThatBreakOffAreNotTakenForTestsThatAreGone",
	},
	{
		Name: "a test that nobody finds is taken for one that refuses",
		File: judged,
		Old:  "			found = append(found, p.untested())",
		New:  "			good = append(good, p)",
		Test: ways,
	},
	{
		Name: "a test that fails with no fault is taken for one that refuses",
		File: judged,
		Old:  `			found = append(found, p.problem("%s does not pass without it", p.Test))`,
		New:  "			good = append(good, p)",
		Test: ways,
	},
	{
		Name: "a test that has the beginning of the name of another one runs in its place",
		File: judged,
		Old:  `		parts[i] = "^" + regexp.QuoteMeta(part) + "$"`,
		New:  "		parts[i] = regexp.QuoteMeta(part)",
		Test: ways,
	},
	{
		Name: "a test that hangs is taken for one that refuses",
		File: judged,
		Old:  `		return "does not end with it, and a test has to fail by itself"`,
		New:  `		return ""`,
		Test: "TestATestThatHangsRefusesNothing",
	},
	{
		Name: "a test whose program the system ended is taken for one that refuses",
		File: judged,
		Old:  `	case p.ended(o) != "FAIL":`,
		New:  "	case false:",
		Test: ways,
	},
	{
		Name: "a planted fault reaches the Docker of the computer",
		File: judged,
		Old:  "slices.Concat(offline, w.environment, []string{chosen",
		New:  "slices.Concat(offline, []string{chosen",
		Test: ways,
	},
	{
		Name: "a test that was cut is taken for one that refuses",
		File: judged,
		Old:  "						v.err = cmp.Or(v.err, err)\n						return\n",
		New:  "						err = nil\n",
		Test: cut + "with_its_fault",
	},
	{
		Name: "the faults of a package whose tests were cut are left out",
		File: judged,
		Old:  "			v.err = cmp.Or(v.err, err) // one that ends the list ends each run\n",
		New:  "			_ = err\n",
		Test: cut + "with_none",
	},
	{
		Name: "a fault that two files add is judged and counted twice",
		File: "check/overlay.go",
		Old:  "if named[p.Name] {",
		New:  "if false {",
		Test: ways,
	},
	{
		Name: "a fault whose test only another system has fails here",
		File: judged,
		Old:  `		case f.System != "" && f.System != runtime.GOOS:`,
		New:  "		case false:",
		Test: system,
	},
	{
		Name: "a fault whose test only this system has is judged by nobody",
		File: judged,
		Old:  `		case f.System != "" && f.System != runtime.GOOS:`,
		New:  `		case f.System != "":`,
		Test: system,
	},
	{
		Name: "a fault of a system that has no machine is judged by nobody",
		File: judged,
		Old:  `		case f.System != "" && !slices.Contains(systems, f.System):`,
		New:  "		case false:",
		Test: system,
	},
	{
		Name: "a fault whose text is there twice is planted at the first place",
		File: "check/overlay.go",
		Old:  "	case count > 1:",
		New:  "	case false:",
		Test: ways,
	},
	{
		Name: "the faults of a package that does not build are taken for judged",
		File: judged,
		Old:  `				v.left = append(v.left, fmt.Sprintf("%d faults of %s, which does not build", len(here), in))` + "\n",
		Test: "TestAFaultThatDoesNotCompile",
	},
	{
		Name: "the faults of a folder that has no test are not named",
		File: judged,
		Old:  "					v.add(p.untested())\n",
		New:  "					_ = p\n",
		Test: ways,
	},
}
