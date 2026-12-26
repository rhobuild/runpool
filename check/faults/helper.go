// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	ear   = "internal/helper/order/ear.go"
	order = "internal/helper/order/order.go"
	word  = "internal/helper/order/word.go"
	fits  = "TestWhatIsSaidAlwaysFits"
)

func init() { List = append(List, helper...) }

// helper is what would let the controller and the program beside a job take one
// thing for another.
var helper = []Fault{
	{
		Name: "a helper passes over a part of its order that it does not know",
		File: order,
		Old:  "	reader.DisallowUnknownFields()\n",
		Test: "TestWhatIsNotKnownIsRefused",
	},
	{
		Name: "a helper passes over what comes after its order",
		File: order,
		Old:  "	if _, err := reader.Token(); !errors.Is(err, io.EOF) {",
		New:  "	if false {",
		Test: "TestWhatIsNotKnownIsRefused",
	},
	{
		Name: "an order of a later version is refused by the name of a field",
		File: order,
		Old: `	if err := checkVersion(first.Version); err != nil {
		return Order{}, err
	}
`,
		Test: "TestAnOrderOfALaterVersionIsNamed",
	},
	{
		Name: "an order that is not whole is written",
		File: order,
		Old: `	if err := o.check(); err != nil {
		return nil, err
	}
`,
		Test: "TestAnOrderThatIsNotWholeIsRefused",
	},
	{
		Name: "an order that is not whole is read",
		File: order,
		Old: `	if err := o.check(); err != nil {
		return Order{}, err
	}
`,
		Test: "TestAnOrderThatIsNotWholeIsRefused",
	},
	{
		Name: "a reason that is too long for a line is not said at all",
		File: word,
		Old:  "	if errors.Is(err, errLong) {",
		New:  "	if false {",
		Test: fits,
	},
	{
		Name: "a line is measured by its text and not by its bytes",
		File: word,
		Old:  "	if len(line) >= MaxLine {",
		New:  "	if len(w.Why) >= MaxLine {",
		Test: fits + "/what_takes_six_bytes",
	},
	{
		Name: "a list of what an image lacks is cut and looks whole",
		File: word,
		Old:  "			if left := len(names) - len(w.Names); left > 0 {",
		New:  "			if left := 0; left > 0 {",
		Test: fits + "/many_names",
	},
	{
		Name: "a reason is cut and looks whole",
		File: word,
		Old:  ` + " (cut)" })`,
		New:  " })",
		Test: fits + "/one_byte_more",
	},
	{
		Name: "a reason is cut in the middle of a character",
		File: word,
		Old:  `strings.ToValidUTF8(whole[:n], "")`,
		New:  "whole[:n]",
		Test: fits + "/a_character_of_four_bytes",
	},
	{
		Name: "a line that names no word is taken for one",
		File: word,
		Old:  `	if w.Word == "" {`,
		New:  "	if false {",
		Test: "FuzzHear",
	},
	{
		Name: "a line whose field has another form is taken for a word",
		File: word,
		Old:  "	if err := json.Unmarshal(line, &w); err != nil {",
		New:  `	if err := json.Unmarshal(line, &w); err != nil && w.Word == "" {`,
		Test: "TestALineThatIsNotWholeIsNoWord",
	},
	{
		Name: "a helper that could not speak goes on as if it had",
		File: word,
		Old:  "		_, err = out.Write(line)",
		New:  "		_, _ = out.Write(line)",
		Test: "TestAWordThatNobodyGetsIsAnError",
	},
	{
		Name: "what a job writes beside its word reaches the controller",
		File: ear,
		Old:  "		e.word(Word{Word: Busy})",
		New:  "		e.word(word)",
		Test: "TestWhatAJobWritesIsNotGivenOn",
	},
	{
		Name: "a job says that its capsule failed, and is believed",
		File: ear,
		Old:  "		if e.begun {",
		New:  "		if false {",
		Test: "TestAJobCannotSpeakForTheHelper/after_ready",
	},
	{
		Name: "a job is blamed for what the helper said before a gap in the log",
		File: ear,
		Old:  "			if word.Word != Ready {",
		New:  "			if true {",
		Test: "TestALogThatIsReadAgainTellsNothing",
	},
	{
		Name: "a controller that starts again believes a job that was running",
		File: ear,
		Old:  "begun: begun, ",
		Test: "TestAJobCannotSpeakForTheHelper/after_the_credential_was_sent",
	},
	{
		Name: "a job fills the log of the controller with lines that are no words",
		File: ear,
		Old:  "		e.told[remark] = true\n",
		Test: "TestARemarkIsToldOnce",
	},
}
