// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	historyRows    = "internal/state/history.go"
	forgottenAt    = "TestARunnerIsForgottenAtItsAge"
	reachesNoOther = "TestALateWordReachesNoOtherRunner"
	endsInParts    = "TestALongHistoryEndsInParts"
	keepsItsSize   = "TestAYearKeepsItsSize"
)

func init() { List = append(List, endlessHistory...) }

// endlessHistory is what would have the store grow for ever, or lose what is not
// old yet.
var endlessHistory = []Fault{
	{
		Name: "a runner is forgotten at its end, whatever the age of the history",
		File: historyRows,
		Old:  "stamp(tx.now.Add(-age))",
		New:  "stamp(tx.now)",
		Test: forgottenAt,
	},
	{
		Name: "the history is kept for twice its age",
		File: historyRows,
		Old:  "stamp(tx.now.Add(-age))",
		New:  "stamp(tx.now.Add(-2 * age))",
		Test: forgottenAt,
	},
	{
		Name: "a long history ends by its first part alone",
		File: historyRows,
		Old:  "return forgotten == forgottenAtOnce, err",
		New:  "return forgotten > forgottenAtOnce, err",
		Test: endsInParts,
	},
	{
		Name: "an entry that was closed once stays in the store for ever",
		File: kept,
		Old:  "text, err := encode(kept)",
		New:  "text, err := encode(append(before, kept...))",
		Test: keepsItsSize,
	},
	{
		Name: "a scale set keeps each word that a job ever asked by",
		File: setWords,
		Old:  "row.AskedJSON, err = encode(asked)",
		New: `_ = decode("asked_json", row.AskedJSON, &asked)
		for _, word := range words {
			asked[word] = tx.now
		}
		row.AskedJSON, err = encode(asked)`,
		Test: keepsItsSize,
	},
	{
		Name: "the runners of a scale set that was deleted are never forgotten",
		File: scaleSets,
		Old:  "ScaleSet: inSet(id), EndedBefore",
		New:  "ScaleSet: inSet(0), EndedBefore",
		Test: keepsItsSize,
	},
	{
		Name: "a new runner takes the number of one that was forgotten",
		File: runnerRows,
		Old:  "number, err := tx.q.NextRunner(tx.ctx)",
		New: `open, err := tx.q.OpenRunners(tx.ctx)
	number := int64(len(open)) + 1`,
		Test: reachesNoOther,
	},
}
