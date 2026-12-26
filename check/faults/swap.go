// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	cellSwap     = "check/cell/install/swap.go"
	hasSwap      = "TestAMachineHasSwapForTheSuites"
	saysNoneSwap = "TestAMachineThatDoesNotTellItsSwapIsNotTaken"
)

func init() { List = append(List, swaps...) }

// swaps is what would leave a suite without the swap that it fills.
var swaps = []Fault{
	{
		Name: "a machine with no swap stays without it",
		File: cellSwap,
		Old:  `areas != ""`,
		New:  `areas == areas`,
		Test: hasSwap,
	},
	{
		Name: "a machine that has swap gets more",
		File: cellSwap,
		Old:  `areas != ""`,
		New:  `areas != areas`,
		Test: hasSwap,
	},
	{
		Name: "a machine that takes no swap passes for one that has it",
		File: cellSwap,
		Old:  "if err := m.do(ctx, call[0], call[1:]...); err != nil {",
		New:  "if err := m.do(ctx, call[0], call[1:]...); false {\n			_ = err",
		Test: hasSwap,
	},
	{
		Name: "a machine that does not tell its swap passes for one that has it",
		File: cellSwap,
		Old:  "		return err\n	}\n	// The first line",
		New:  "		return nil\n	}\n	// The first line",
		Test: saysNoneSwap,
	},
}
