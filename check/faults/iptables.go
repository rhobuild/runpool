// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	compiles = "build/iptables/build.go"
	fetches  = "build/iptables/fetch.go"
	packs    = "build/iptables/pack.go"
	compiled = "TestTheBuildHasNoNetworkAndLeavesNothing/"
)

func init() { List = append(List, iptables...) }

// iptables is what would let the program that writes the rules be another one
// than its recipe tells, or be given without its sources.
var iptables = []Fault{
	{
		Name: "an archive with other bytes is compiled",
		File: fetches, Old: "err = isSum(got, s.SHA256)", New: "",
		Test: "TestASourceIsItsChecksum/both_have_other_bytes",
	},
	{
		Name: "a program with other bytes than the recorded ones is delivered",
		File: compiles, Old: "return isSum(content, t.sha256)", New: "return nil",
		Test: "TestTheProgramIsTheRecordedOne",
	},
	{
		Name: "a program that asks for a loader is taken for a static one",
		File: compiles, Old: "part.Type == elf.PT_INTERP || ", New: "",
		Test: "TestTheProgramIsStatic/asks_for_a_loader",
	},
	{
		Name: "the build may fetch what its recipe does not name",
		File: compiles, Old: `"--network", "none", `, New: "",
		Test: compiled + "all_goes_well",
	},
	{
		Name: "a build that breaks leaves its container",
		File: compiles, Old: `docker(ending, "rm", "--force", container)`, New: `docker(ending, "inspect", container)`,
		Test: compiled + "a_step_breaks",
	},
	{
		Name: "a folder that was there before is delivered with what it had",
		File: compiles, Old: "!errors.Is(err, fs.ErrNotExist)", New: "err != nil && !errors.Is(err, fs.ErrNotExist)",
		Test: "TestTheFolderIsThereWhenAllIsRight",
	},
	{
		Name: "a release is given with a source less",
		File: packs, Old: "range sources", New: "range sources[1:]",
		Test: "TestThePackHoldsEachSource",
	},
}
