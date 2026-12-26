// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	secret  = "internal/secret/secret.go"
	rule    = "test/tree/secrets_test.go"
	printed = "TestNothingPrintsIt/"
	asked   = "TestEachMethodHidesIt/"
	judge   = "TestWhatShowsASecret/"
)

func init() { List = append(List, secrets...) }

// secrets is what would let a secret be read where a value is printed.
var secrets = []Fault{
	{
		Name: "fmt prints a secret",
		File: secret,
		Old:  "fmt.Fprint(state, hidden)",
		New:  "fmt.Fprint(state, t.Reveal())",
		Test: printed + "%+v",
	},
	{
		Name: "a printer that is not fmt gets a secret",
		File: secret,
		Old:  "return hidden",
		New:  "return t.Reveal()",
		Test: asked + "String",
	},
	{
		Name: "a printer that writes values as Go does gets a secret",
		File: secret,
		Old:  "return t.String()",
		New:  "return t.Reveal()",
		Test: asked + "GoString",
	},
	{
		Name: "the log has a secret",
		File: secret,
		Old:  "return slog.StringValue(hidden)",
		New:  "return slog.StringValue(t.Reveal())",
		Test: printed + "a_log",
	},
	{
		Name: "a document has a secret",
		File: secret,
		Old:  "return []byte(hidden), nil",
		New:  "return []byte(t.Reveal()), nil",
		Test: printed + "YAML",
	},
	{
		Name: "two secrets of one length are taken for the same",
		File: secret,
		Old:  "return subtle.ConstantTimeCompare([]byte(t.Reveal()), []byte(u.Reveal())) == 1",
		New:  "return subtle.ConstantTimeEq(int32(len(t.Reveal())), int32(len(u.Reveal()))) == 1",
		Test: "TestASecretIsComparedByItsText",
	},
	{
		Name: "a secret that is missing is taken for one",
		File: secret,
		Old:  `return t.Reveal() == ""`,
		New:  "return t.reveal == nil",
		Test: "TestThereIsASecretOrThereIsNone",
	},
	{
		Name: "a line of the log may show a secret",
		File: rule,
		Old:  `				if node.Sel.Name == "Reveal" {`,
		New:  `				if node.Sel.Name == "Reveal" && !strings.Contains(string(source), "slog.") {`,
		Test: judge + "a_line_of_the_log",
	},
	{
		Name: "a secret is kept as bytes",
		File: rule,
		Old:  `kept != "secret.Text"`,
		New:  `kept != "secret.Text" && kept != "[]byte"`,
		Test: judge + "a_field_of_bytes",
	},
	{
		Name: "a secret is kept as text in a field of a longer name",
		File: rule,
		Old:  "strings.HasSuffix(strings.ToLower(field), end)",
		New:  "strings.ToLower(field) == end",
		Test: judge + "the_address_of_a_text",
	},
}
