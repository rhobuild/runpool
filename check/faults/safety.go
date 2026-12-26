// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

func init() { List = append(List, safety...) }

// safety is what would let a workflow give away what it should not, with the
// check that judges it green.
var safety = []Fault{
	{
		Name: "a workflow of one job may ask for every permission",
		File: "check/safety.go",
		Old:  "--persona=pedantic",
		New:  "--persona=regular",
		Test: "TestAWorkflowIsJudgedByWhatItGives/nothing_is_wrong",
	},
	{
		Name: "a rule of zizmor that somebody turns off is not told",
		File: "check/exposed.go",
		Old:  `if !told[fmt.Sprintf("%d %s", i, f.rule)] {`,
		New:  `if i < 0 {`,
		Test: "TestAWorkflowIsJudgedByWhatItGives/a_rule_that_is_off_lets_its_fault_pass",
	},
	{
		Name: "a rule that refuses every workflow is taken for one that sees the fault",
		File: "check/exposed.go",
		Old:  `if in == "closed" {`,
		New:  `if in == "" {`,
		Test: "TestAWorkflowIsJudgedByWhatItGives/a_rule_that_refuses_all_proves_nothing",
	},
	{
		Name: "a computer judges with another zizmor than GitHub",
		File: "check/safety.go",
		Old:  "strings.TrimSpace(o.stdout) == want",
		New:  `strings.HasPrefix(o.stdout, "zizmor ")`,
		Test: "TestZizmorIsTheOneOfItsPins/an_older_one_is_here",
	},
	{
		Name: "pip takes a zizmor whose checksum nobody compared",
		File: "check/safety.go",
		Old:  `"--require-hashes", `,
		New:  "",
		Test: "TestZizmorIsTheOneOfItsPins/an_older_one_is_here",
	},
	{
		Name: "pip compiles zizmor with what it takes from the network",
		File: "check/safety.go",
		Old:  `"--only-binary=:all:", `,
		New:  "",
		Test: "TestZizmorIsTheOneOfItsPins/it_is_not_here",
	},
	{
		Name: "the Python of macOS cannot bring zizmor",
		File: "check/safety.go",
		Old:  `"--ignore-requires-python", `,
		New:  "",
		Test: "TestZizmorIsTheOneOfItsPins/it_is_not_here",
	},
}
