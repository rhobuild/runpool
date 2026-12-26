// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	regenerated = "check/generated.go"
	compared    = "TestEachStoreIsCompared"
)

func init() { List = append(List, generated...) }

// generated is what would let the code of a store differ from its queries, or
// take away what a person wrote beside it.
var generated = []Fault{
	{
		Name: "the code of the second store is never compared",
		File: regenerated,
		Old:  "range into {",
		New:  "range into[:1] {",
		Test: compared,
	},
	{
		Name: "a file that a person wrote beside the code of a store is told to go",
		File: regenerated,
		Old:  "written{s.code, s.suffix}",
		New:  `written{s.code, ".go"}`,
		Test: compared,
	},
}
