// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	loopRows     = "internal/state/loops.go"
	failingSince = "TestALoopThatFailsSaysSinceWhen"
	everyLoop    = "TestEveryLoopIsTold"
)

func init() { List = append(List, loopSigns...) }

// loopSigns is what would hide a loop that stopped, or since when one fails.
var loopSigns = []Fault{
	{
		Name: "a loop that keeps failing says each time that it has just begun to",
		File: loopRows,
		Old:  "since = tx.since(row.ErrorSince)",
		New:  "since = max(stamp(tx.now), row.ErrorSince)",
		Test: failingSince,
	},
	{
		Name: "a loop that works again still says since when it failed",
		File: loopRows,
		Old: `if failed != "" {
		since = tx.since(row.ErrorSince)
	}`,
		New:  "since = tx.since(row.ErrorSince)",
		Test: failingSince,
	},
	{
		Name: "a pass that failed is no sign of life",
		File: loopRows,
		Old:  "BeatAt: stamp(tx.now), Error",
		New:  `BeatAt: map[bool]int64{true: stamp(tx.now), false: row.BeatAt}[failed == ""], Error`,
		Test: failingSince,
	},
	{
		Name: "a loop that never gave a sign is not told",
		File: loopRows,
		Old: `all[i].Name = name
		for`,
		New:  "for",
		Test: everyLoop,
	},
	{
		Name: "a loop that nobody knows gives a sign",
		File: loopRows,
		Old:  "if !slices.Contains(loops[:], loop) {",
		New:  `if loop == "" && !slices.Contains(loops[:], loop) {`,
		Test: everyLoop,
	},
	{
		Name: "what failed in a loop takes what it wants of the store",
		File: loopRows,
		Old:  "Error: cut(failed)",
		New:  "Error: failed",
		Test: everyLoop,
	},
	{
		Name: "the signs of the loops are told as if there were none when they cannot be read",
		File: loopRows,
		Old: `rows, err := v.q.Loops(v.ctx)
	if err != nil {
		return nil, err`,
		New: `rows, err := v.q.Loops(v.ctx)
	if err != nil {
		return nil, nil`,
		Test: "TestAListThatIsCutEndsItsChange/loops",
	},
}
