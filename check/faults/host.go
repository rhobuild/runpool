// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	kept      = "internal/state/host.go"
	inColumn  = "internal/state/columns.go"
	measured  = "TestAFailedMeasureKeepsTheLastOne"
	entry     = "TestAnEntryIsToldFromWhenItClosed"
	admitted  = "TestAdmissionSaysSinceWhen"
	shortened = "TestATextIsCut"
)

func init() { List = append(List, host...) }

// host is what would say something false of the machine to whoever decides by
// the store, or to whoever reads what it says.
var host = []Fault{
	{
		Name: "a measure that failed makes the last one look new",
		File: kept,
		Old:  "DisksAt: row.DisksAt",
		New:  "DisksAt: stamp(tx.now)",
		Test: measured,
	},
	{
		Name: "a measure that failed takes the last one away",
		File: kept,
		Old:  "DisksJSON: row.DisksJSON",
		New:  `DisksJSON: "[]"`,
		Test: measured,
	},
	{
		Name: "measures that go on failing seem to have begun now",
		File: kept,
		Old:  "tx.since(row.DisksSince)",
		New:  "stamp(tx.now)",
		Test: measured,
	},
	{
		Name: "a proof that goes on failing seems to have begun now",
		File: kept,
		Old:  "tx.since(row.ProofSince)",
		New:  "tx.since(0 * row.ProofSince)",
		Test: "TestAProofThatFailsSaysSinceWhen",
	},
	{
		Name: "a machine that nobody has judged admits jobs",
		File: kept,
		Old:  `row.AdmissionCode == "" && row.AdmissionSince != 0`,
		New:  `row.AdmissionCode == ""`,
		Test: "TestWhatIsKnownIsGivenBack",
	},
	{
		Name: "admission seems to open again at each look",
		File: kept,
		Old:  "if admission(row).Open {",
		New:  "if admission(row).Open && false {",
		Test: admitted,
	},
	{
		Name: "admission is open, and says why it is closed",
		File: kept,
		Old:  "AdmissionSince: stamp(tx.now)}",
		New:  "AdmissionSince: stamp(tx.now), AdmissionText: row.AdmissionText}",
		Test: admitted,
	},
	{
		Name: "admission seems to close again at each look",
		File: kept,
		Old:  "after(admission(row).Trouble, tx.now)",
		New:  "after(Trouble{Text: row.AdmissionText}, tx.now)",
		Test: admitted,
	},
	{
		Name: "an entry that goes on closed seems to have closed now",
		File: kept,
		Old:  "former = b.Trouble",
		New:  "former = Trouble{}",
		Test: entry,
	},
	{
		Name: "an entry takes the moment of another at the same address",
		File: kept,
		Old:  "b.URL == e.URL && b.Group == e.Group",
		New:  "b.URL == e.URL",
		Test: entry,
	},
	{
		Name: "an entry takes the moment of another address with the same group",
		File: kept,
		Old:  "b.URL == e.URL && b.Group == e.Group",
		New:  "b.Group == e.Group",
		Test: entry,
	},
	{
		Name: "an entry that opened is still told as closed",
		File: kept,
		Old:  "text, err := encode(kept)",
		New:  "text, err := encode(append(before, kept...))",
		Test: entry,
	},
	{
		Name: "another trouble has the moment of the one before it",
		File: "internal/state/trouble.go",
		Old:  "t.Code == before.Code",
		New:  `before.Code != ""`,
		Test: admitted,
	},
	{
		Name: "a trouble with no code is kept, and is read as none",
		File: "internal/state/trouble.go",
		Old:  `t.Code == ""`,
		New:  "false",
		Test: "TestAFailureWithNoReasonIsRefused",
	},
	{
		Name: "a text of any length goes to the store",
		File: inColumn,
		Old:  "len(text) <= textLimit",
		New:  "true",
		Test: shortened,
	},
	{
		Name: "a text ends in half a character",
		File: inColumn,
		Old:  "!utf8.RuneStart(text[end])",
		New:  "!utf8.RuneStart(text[end]) && false",
		Test: shortened,
	},
	{
		Name: "a field that nobody knows is dropped in silence",
		File: inColumn,
		Old:  "json.RejectUnknownMembers(true)",
		New:  "json.RejectUnknownMembers(false)",
		Test: "TestAnUnknownFieldIsRefused/a_field",
	},
	{
		Name: "a list that nobody can read is replaced by a new one",
		File: kept,
		Old:  "err := decode(\"entries_json\", row.EntriesJSON, &before); err != nil",
		New:  "err := decode(\"entries_json\", row.EntriesJSON, &before); false",
		Test: "TestWhatCannotBeReadIsNotReplaced",
	},
	{
		Name: "a time that never was is kept as one of the year 1",
		File: inColumn,
		Old:  "t.IsZero()",
		New:  "false",
		Test: "TestWhatNeverWasIsZeroInARow",
	},
	{
		Name: "what one change wrote has several moments",
		File: kept,
		Old:  "NetworksJSON: text, NetworksAt: stamp(tx.now)",
		New:  "NetworksJSON: text, NetworksAt: stamp(time.Now())",
		Test: "TestWhatIsKnownIsGivenBack",
	},
	{
		Name: "a moment inside a list is finer than the one of a column",
		File: "internal/state/update.go",
		Old:  ".Truncate(time.Millisecond)",
		New:  "",
		Test: entry,
	},
	{
		Name: "a column is written and told to nobody",
		File: kept,
		Old:  "DisksSince: moment(row.DisksSince),",
		New:  "",
		Test: "TestEveryColumnIsWrittenAndRead/host.disks_since",
	},
}
