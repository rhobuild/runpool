// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	judgesDocker = "check/docker.go"
	suitesRun    = "TestTheSuitesRunOnTheMachineThatIsNamed"
	suitesLeave  = "TestEachThingThatASuiteLeavesIsTold"
	nothingMade  = "TestNothingIsMadeOnAnotherMachine/"
	unlisted     = "TestWhatNobodyCouldListIsNotHeld"
)

func init() { List = append(List, suites...) }

// suites is what would let a suite pass that did not run, or make its containers on
// a computer that somebody uses.
var suites = []Fault{
	{
		Name: "the suites run on a machine that is not the one of the name",
		File: judgesDocker,
		Old:  "len(different) > 0 {",
		New:  "len(different) > 5 {",
		Test: nothingMade + "another_machine",
	},
	{
		Name: "the suites run on a machine that does not say what it is",
		File: judgesDocker,
		Old:  "	if err != nil {\n		return facts, \"\", err\n	}\n	if different",
		New:  "	if err != nil {\n		return facts, \"\", nil\n	}\n	if different",
		Test: nothingMade + "an_engine_with_no_word_for_its_store",
	},
	{
		Name: "the suites are asked for beside other checks, with no machine",
		File: "check/checks.go",
		Old:  "		if name == docker {",
		New:  "		if false {",
		Test: "TestACallOfDockerNamesItsMachine",
	},
	{
		Name: "no engine answers and the suites pass",
		File: judgesDocker,
		Old:  `v.left = []string{"every suite, since " + none}`,
		New:  "v.read = 1",
		Test: nothingMade + "no_engine",
	},
	{
		Name: "a suite starts a capsule that is not the one of the tree",
		File: judgesDocker,
		Old:  "made.code() != holds {",
		New:  "made.code() == stopped {",
		Test: nothingMade + "an_image_that_does_not_hold",
	},
	{
		Name: "a suite starts whatever capsule the machine had",
		File: judgesDocker,
		Old:  `"tag", starts, developed)`,
		New:  `"tag", starts, developed[:7])`,
		Test: suitesRun,
	},
	{
		Name: "the capsule of the tree gets no name and the suites start",
		File: judgesDocker,
		Old:  "developed); v.err != nil {",
		New:  "developed); false {",
		Test: nothingMade + "a_capsule_that_gets_no_name",
	},
	{
		Name: "the command asks another engine than the suites",
		File: judgesDocker,
		Old:  `t.over(anyPlatform[0], "DOCKER_CONTEXT=default")`,
		New:  "t.over(anyPlatform[0])",
		Test: suitesRun,
	},
	{
		Name: "what only an engine shows is planted nowhere",
		File: judgesDocker,
		Old:  "refused(ctx, t, faults.Engine, besideDocker)",
		New:  "refused(ctx, t, faults.Engine[:0], besideDocker)",
		Test: suitesRun,
	},
	{
		Name: "a test that skips beside Docker passes",
		File: judgesDocker,
		Old:  "[]string{t.path(folder)}}, besideDocker)",
		New:  "[]string{t.path(folder)}}, where{environment: besideDocker.environment, waiting: waiting, whole: besideDocker.whole})",
		Test: suitesLeave,
	},
	{
		Name: "a suite with no test passes behind the one beside it",
		File: "check/verdict.go",
		Old:  "part.code() == partial && len(part.left) == 0 {",
		New:  "false {",
		Test: suitesLeave,
	},
	{
		Name: "what a suite left cannot be listed and the suite passes",
		File: judgesDocker,
		Old:  "	v.err = err\n	return v\n",
		New:  "	return v\n",
		Test: unlisted,
	},
	{
		Name: "a suite that could not be judged passes behind the one beside it",
		File: "check/verdict.go",
		Old:  "cmp.Or(v.err, part.err)",
		New:  "cmp.Or(v.err)",
		Test: unlisted,
	},
	{
		Name: "a container that ended is left and not told",
		File: judgesDocker,
		Old:  `"ps", "--all",`,
		New:  `"ps",`,
		Test: suitesLeave,
	},
	{
		Name: "a network is left and not told",
		File: judgesDocker,
		Old:  "		{\"the network \", []string{\"network\", \"ls\", \"--format\", \"{{.Name}}\"}},\n",
		Test: suitesLeave,
	},
	{
		Name: "a volume is left and not told",
		File: judgesDocker,
		Old:  "		{\"the volume \", []string{\"volume\", \"ls\", \"--format\", \"{{.Name}}\"}},\n",
		Test: suitesLeave,
	},
}
