// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package document

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// fields are the names of the format that these tests read.
var fields = []string{"apiVersion", "profiles", "name", "labels", "memory", "env", "credentials", "token"}

func read(t *testing.T, file string) Value {
	t.Helper()
	v, err := Read("config.yaml", []byte(file), fields)
	if err != nil {
		t.Fatalf("it is refused: %v", err)
	}
	return v
}

// refuses asks for the whole text of a refusal, so nothing of the file is in it
// that the test does not have.
func refuses(t *testing.T, file string, want ...string) {
	t.Helper()
	_, err := Read("config.yaml", []byte(file), fields)
	if err == nil {
		t.Fatalf("it is read; want it refused with %q", want)
	}
	if got := err.Error(); got != strings.Join(want, "\n") {
		t.Errorf("it is refused with\n%s\nand has to be with\n%s", got, strings.Join(want, "\n"))
	}
	var problems Problems
	if !errors.As(err, &problems) || len(problems) != len(want) {
		t.Errorf("the error is %T with %d problems; want Problems with %d", err, len(problems), len(want))
	}
}

// whole is a value and all that it has inside, each in a line.
func whole(v Value) string {
	line := fmt.Sprintf("%s %s %q %s %q %q\n", v.Key, v.Place, v.Field, v.Kind(), v.Name(), v.Text())
	for _, inside := range v.Inside() {
		line += whole(inside)
	}
	return strings.ReplaceAll(line, "config.yaml:", "")
}

// TestEachValueHasItsPlace, in characters and not in bytes, its path and what
// was written there. A mark that an editor puts at the start is not of the file.
func TestEachValueHasItsPlace(t *testing.T) {
	const want = `1:1 1:1 "" mapping "" ""
1:1 1:13 "apiVersion" text "apiVersion" "v2"
2:1 3:3 "profiles" list "profiles" ""
3:5 3:5 "profiles[0]" mapping "" ""
3:5 3:11 "profiles[0].name" text "name" "añb"
4:5 5:7 "profiles[0].env" mapping "env" ""
5:7 5:12 "profiles[0].env.?" text "MÁS" "1"
6:5 6:5 "profiles[1]" mapping "" ""
6:6 6:14 "profiles[1].labels" list "labels" ""
6:15 6:15 "profiles[1].labels[0]" text "" "é"
6:18 6:18 "profiles[1].labels[1]" text "" "b"
`
	file := "apiVersion: v2\nprofiles:\n  - name: añb\n    env:\n      MÁS: 1\n  - {labels: [é, b]}\n"
	if got := whole(read(t, file)); got != want {
		t.Errorf("it is read as\n%s\nand has to be\n%s", got, want)
	}
	if got := whole(read(t, "\ufeff"+file)); got != want {
		t.Errorf("with a mark at its start it is read as\n%s", got)
	}
}

// TestWhatIsWrittenCounts: YAML makes a number, a date or a yes of some texts, and
// the 1 that it makes of 1.9 processes was never written.
func TestWhatIsWrittenCounts(t *testing.T) {
	for _, text := range []string{"0", "010", "0x10", "1_000", "1.9", "1e3", "+1", "yes", "True", "2026-12-26", ".inf", "a b"} {
		if got := read(t, "memory: "+text+"\n").Inside()[0]; got.Kind() != Text || got.Text() != text {
			t.Errorf("%s is read as the %s %q", text, got.Kind(), got.Text())
		}
	}
}

// TestNothingIsNotAnEmptyText: a field that says nothing was forgotten, and one
// that says "" was not.
func TestNothingIsNotAnEmptyText(t *testing.T) {
	for written, want := range map[string]Kind{
		"": Nothing, " null": Nothing, " ~": Nothing, " # a note": Nothing,
		` ""`: Text, " ''": Text, ` "null"`: Text, " '~'": Text, " nulls": Text, " []": List, " {}": Mapping,
	} {
		if got := read(t, "memory:"+written+"\n").Inside()[0]; got.Kind() != want {
			t.Errorf("memory:%s is %s; want %s", written, got.Kind(), want)
		}
	}
}

// TestOnlyPlainYAML: each of these is a value that is not where it is read, or one
// that nobody sees.
func TestOnlyPlainYAML(t *testing.T) {
	for _, test := range []struct{ name, file, want string }{
		{"an anchor", "name: &a b\n", "config.yaml:1:7: name: " + another},
		{"an alias", "name: &a b\nmemory: *a\n", "config.yaml:1:7: name: " + another + "\nconfig.yaml:2:9: memory: " + another},
		{"an alias of nothing", "name: *a\n", "config.yaml:1:7: " + another},
		{"an anchor on a key", "&a name: b\n", "config.yaml:1:1: name: " + another},
		{"a tag on a key", "!!str name: b\n", "config.yaml:1:1: name: " + typed},
		{"an alias as a key", "name: &a b\n*a : c\n", "config.yaml:1:7: name: " + another + "\nconfig.yaml:2:1: ?: " + another},
		{"a text that looks like one", "name: *.example.com\n", "config.yaml:1:7: " + another},
		{"a sign alone", "name: &\n", "config.yaml:1:7: " + another},
		{"a merge key", "env:\n  <<: {name: a}\n", "config.yaml:2:3: env.?: it is a merge key: write the fields themselves"},
		{"a tag", "memory: !!int 1\n", "config.yaml:1:9: memory: " + typed},
		{"a tag of a list", "labels: !set [a]\n", "config.yaml:1:9: labels: " + typed},
		{"a tag with no name", "memory: ! 1\n", "config.yaml:1:9: memory: " + typed},
		{"a tag of nothing", "memory: !a!b 1\n", "config.yaml:1:9: " + typed},
		{"a tag that is not closed", "memory: !<a 1\n", "config.yaml:1:9: " + typed},
		{"a second document", "name: a\n---\nname: b\n", "config.yaml:2:1: a second document begins here, and a file has one"},
		{"a second one that is broken", "name: a\n---\nname: [\n", "config.yaml:4:1: a value is missing here"},
		{"a list as a key", "? [a, b]\n: c\n", "config.yaml:1:3: ?: a key has to be one text"},
		{"UTF-16", "\xff\xfen\x00:\x00 \x00a\x00", "config.yaml:1:1: a character here is not UTF-8"},
		{"Latin-1", "name: a\n# caf\xe9\n", "config.yaml:2:6: a character here is not UTF-8"},
		{"a control character", "name: a\x7fb\n", "config.yaml:1:8: a character here is one that nobody sees"},
		{"a control character after a tab and letters of more bytes", "é:\t日\x7f\n", "config.yaml:1:5: a character here is one that nobody sees"},
		{"an end of line that no editor shows", "name: a\u2028memory: 1\n", "config.yaml:1:8: a character here is one that nobody sees"},
		{"what is no character", "name: a\ufffe\n", "config.yaml:1:8: a character here is one that nobody sees"},
		{"half an end of line", "name: a\rmemory: 1\n", "config.yaml:1:8: a character here is one that nobody sees"},
		{"a mark of byte order in a comment", "# a\ufeff\n#name: a\nmemory: 1\n", "config.yaml:1:4: a character here is one that nobody sees"},
		{"two marks of byte order", "\ufeff\ufeff#\n#name: a\nmemory: 1\n", "config.yaml:1:1: a character here is one that nobody sees"},
		{"what turns a line round", "name: a # \u202eb\n", "config.yaml:1:11: a character here is one that nobody sees"},
		{"what isolates a part of a line", "name: a # \u2069b\n", "config.yaml:1:11: a character here is one that nobody sees"},
		{"after a mark at the start", "\ufeffname: a\x7f\n", "config.yaml:1:8: a character here is one that nobody sees"},
		{"a space that joins", "name: a\u00a0# b\n", "config.yaml:1:7: name: " + unseen},
		{"a space that joins before a key", "env:\n\u00a0\u00a0a: 1\n", "config.yaml:2:1: ?: " + unseen},
		{"a space of no width", "name: a\u200bb\n", "config.yaml:1:7: name: " + unseen},
		{"a space of no width by its number", `name: "a\u200bb"`, "config.yaml:1:7: name: " + unseen},
		{"a letter that shows nothing", "name: \u3164\n", "config.yaml:1:7: name: " + unseen},
		{"what chooses the form of a letter", "name: a\ufe0f\n", "config.yaml:1:7: name: " + unseen},
		{"an empty pattern of Braille", "name: \u2800\n", "config.yaml:1:7: name: " + unseen},
		{"a control character by its number", `name: "a\x07"`, "config.yaml:1:7: name: " + unseen},
		{"a control character in a key", `"a\0": b`, "config.yaml:1:1: ?: " + unseen},
		{"a text of two lines", "name: |\n  a\n  b\n", "config.yaml:1:7: name: " + unseen},
	} {
		t.Run(test.name, func(t *testing.T) { refuses(t, test.file, strings.Split(test.want, "\n")...) })
	}
	if got := read(t, "---\r\nname:\t'é * & ! <<'\r\n...\r\n").Inside()[0].Text(); got != "é * & ! <<" {
		t.Errorf("a plain file with the lines of Windows is read as %q", got)
	}
	const seen = "ñ é 日本 👩 \ue000 \U000e1000"
	if got := read(t, "name: "+seen+" # a\u00a0: \u26a0\ufe0f \U0001f469\u200d\U0001f4bb \u200f\n").Inside()[0].Text(); got != seen {
		t.Errorf("a text that shows, before a comment with what does not, is read as %q", got)
	}
}

// TestAKeyStandsOnce, wherever it is and with quotes or not. The same key in two
// mappings is another field.
func TestAKeyStandsOnce(t *testing.T) {
	refuses(t, "name: a\nmemory: 1\n\"name\": b\nname: c\n",
		"config.yaml:3:1: name: it is here again, and the first is on line 1",
		"config.yaml:4:1: name: it is here again, and the first is on line 1")
	refuses(t, "profiles:\n  - name: a\n    env:\n      A: 1\n      A: 1\n  - name: b\n",
		"config.yaml:5:7: profiles[0].env.?: it is here again, and the first is on line 4")
}

// TestAFileHasLimits, and one that is at a limit is read.
func TestAFileHasLimits(t *testing.T) {
	long := func(size int) string { return "name: " + strings.Repeat("a", size-len("name: ")) }
	nested := func(levels int) string { // the mapping is one, and so is the text
		return "name: " + strings.Repeat("[", levels-2) + "a" + strings.Repeat("]", levels-2)
	}
	many := func(values int) string { // the mapping and the list are two
		return "labels: [" + strings.Repeat("a,", values-2) + "]"
	}
	for _, test := range []struct {
		name  string
		file  func(int) string
		limit int
		want  string
	}{
		{"bytes", long, 1 << 20, "config.yaml: it has more than 1048576 bytes"},
		{"levels", nested, 32, "config.yaml:1:38: name" + strings.Repeat("[0]", 31) + ": it goes deeper than 32 levels"},
		{"values", many, 20_000, "config.yaml: it has more than 20000 values"},
	} {
		t.Run(test.name, func(t *testing.T) {
			read(t, test.file(test.limit))
			refuses(t, test.file(test.limit+1), test.want)
		})
	}
	t.Run("the library's", func(t *testing.T) {
		refuses(t, nested(20_000), "config.yaml:1:10007: it goes deeper than 32 levels")
		refuses(t, strings.Repeat("- ", 20_000)+"a\n", "config.yaml:1:20001: it goes deeper than 32 levels")
	})
}

// TestAnErrorSaysAHundredProblems, and how many are left. All of them are in it.
func TestAnErrorSaysAHundredProblems(t *testing.T) {
	for repeated, last := range map[int]string{
		100: "config.yaml:101:1: name: it is here again, and the first is on line 1",
		101: "and 1 more",
	} {
		_, err := Read("config.yaml", []byte(strings.Repeat("name: a\n", repeated+1)), fields)
		var problems Problems
		if !errors.As(err, &problems) || len(problems) != repeated {
			t.Fatalf("%d keys that are repeated are %d problems", repeated, len(problems))
		}
		if lines := strings.Split(err.Error(), "\n"); lines[len(lines)-1] != last {
			t.Errorf("%d problems end with %q; want %q", repeated, lines[len(lines)-1], last)
		}
	}
}

// TestABrokenFileNamesItsLine, and what is wrong there in words of ours.
func TestABrokenFileNamesItsLine(t *testing.T) {
	for _, test := range []struct{ name, file, want string }{
		{"no colon", "name: a\nmemory\nenv:\n", "config.yaml:2:1: a key begins here with no colon and space after it"},
		{"no space", "name: a\nmemory:1\nenv:\n", "config.yaml:2:1: a key begins here with no colon and space after it"},
		{"a colon in a text", "é: a: b\n", "config.yaml:1:5: a colon does not go here: put a text that has one in quotes, or indent the line as those above"},
		{"another indent", "env:\n    a: 1\n  b: 2\n", "config.yaml:3:3: a key has to stand here, in line with those above"},
		{"an open list", "labels: [a,\n  b\nname: c\n", "config.yaml:3:5: a comma or the end is missing before this, in the list or mapping that begins on line 1"},
		{"an open mapping", "env: {a: 1\n", "config.yaml:2:1: a comma or the end is missing before this, in the list or mapping that begins on line 1"},
		{"an open list at an end with no line break", "\ufeffa: b\nlabels: [é", "config.yaml:2:11: a comma or the end is missing before this, in the list or mapping that begins on line 2"},
		{"the same in a second document", "a: b\n---\nlabels: [", "config.yaml:3:10: a value is missing here"},
		{"two commas", "labels: [a, , b]\n", "config.yaml:1:13: a value is missing here"},
		{"an open quote", "name: 'a\nmemory: 1\n", "config.yaml:1:7: a quote opens here and is never closed"},
		{"a path of Windows", `name: "C:\dir"`, `config.yaml:1:10: a \ here begins nothing: put a text that has one in single quotes`},
		{"a sign first", "name: @a\n", "config.yaml:1:7: no text begins with this character: put it in quotes or, if it is a tab, indent with spaces"},
		{"a tab before a key", "env:\n\ta: 1\n", "config.yaml:2:1: no text begins with this character: put it in quotes or, if it is a tab, indent with spaces"},
		{"a tab under a key", "env:\n  a: 1\n\tb: 2\n", "config.yaml:3:1: a tab stands here, and only spaces indent a line"},
		{"a tab after a sign", "labels:\n  -\ta: b\n", "config.yaml:2:4: a tab stands here, and only spaces indent a line"},
	} {
		t.Run(test.name, func(t *testing.T) { refuses(t, test.file, test.want) })
	}
}

// TestAnErrorWithNoWordsHereHasItsPlace: a new version of the library may say
// anything, and what it says may have a text of the file.
func TestAnErrorWithNoWordsHereHasItsPlace(t *testing.T) {
	refuses(t, "name: a\n--- [b]#c\n", "config.yaml:2:8: it cannot be read as YAML from here")
	at := yaml.Mark{Line: 3, Column: 7}
	if mark, what := broken(yaml.NewLoadError(yaml.ParserStage, "found ghp7Qz", at, nil)); mark != at || what != "it cannot be read as YAML from here" {
		t.Errorf("an error of the library is told at %s with %q", mark, what)
	}
	if mark, what := broken(errors.New("ghp7Qz")); mark != (yaml.Mark{}) || what != "it cannot be read as YAML" {
		t.Errorf("an error with no place is told at %s with %q", mark, what)
	}
}

// TestAFileBeginsWithAField, and one that has none is not an empty configuration.
func TestAFileBeginsWithAField(t *testing.T) {
	for file, want := range map[string]string{
		"":               "config.yaml: " + empty,
		"# a note\n":     "config.yaml: " + empty,
		"---":            "config.yaml:1:4: it has to begin with a field, which has a colon and a space after its name",
		"---\n":          "config.yaml:2:1: it has to begin with a field, which has a colon and a space after its name",
		"name:a\nenv:\n": "config.yaml:2:4: a colon does not go here: put a text that has one in quotes, or indent the line as those above",
		"name:a\n":       "config.yaml:1:1: it has to begin with a field, which has a colon and a space after its name",
		"- name: a\n":    "config.yaml:1:1: it has to begin with a field, which has a colon and a space after its name",
	} {
		refuses(t, file, want)
	}
}

// TestAWrongFormHidesNoField: whoever judges the fields does it in the same turn,
// and gets nothing of a file that was not read whole or that has no fields.
func TestAWrongFormHidesNoField(t *testing.T) {
	top, err := Read("config.yaml", []byte("name: &a b\nmemory: 1\n"), fields)
	if inside := top.Inside(); err == nil || len(inside) != 2 || inside[1].Text() != "1" {
		t.Errorf("it gives %+v with the error %v", inside, err)
	}
	for _, file := range []string{"name: [\n", "name: " + strings.Repeat("[", 40) + strings.Repeat("]", 40), "- name: a\n", "&a [b]\n"} {
		if top, err := Read("config.yaml", []byte(file), fields); err == nil || top.Kind() != Nothing || top.Inside() != nil {
			t.Errorf("%q gives %s with the error %v", file, top.Kind(), err)
		}
	}
}

// TestFiveErrorsNameFivePlaces: whoever corrects a file does it once.
func TestFiveErrorsNameFivePlaces(t *testing.T) {
	refuses(t, `apiVersion: !v v2
profiles:
  - name: &a runpool
    name: runpool
    env:
      ? {a: b}
      : c
credentials: "\t"
`,
		"config.yaml:1:13: apiVersion: "+typed,
		"config.yaml:3:11: profiles[0].name: "+another,
		"config.yaml:4:5: profiles[0].name: it is here again, and the first is on line 3",
		"config.yaml:6:9: profiles[0].env.?: a key has to be one text",
		"config.yaml:8:14: credentials: "+unseen)
}

// TestNoRefusalRepeatsTheFile: a token may be in any place of a file, and what is
// said of the file is the same with another one there. The two have no character
// in the same place, so a single one would be seen.
func TestNoRefusalRepeatsTheFile(t *testing.T) {
	for _, file := range []string{
		"env:\n  SECRET: a\n  SECRET: b\n",
		"SECRET: {name: a, name: SECRET}\n",
		"token: &SECRET a\n",
		"token: *SECRET\n",
		"token: !SECRET a\n",
		"token: !a!SECRET b\n",
		"token: !<SECRET{>> a\n",
		"token: !SECRET{ a\n",
		"%SECRET a\n---\ntoken: a\n",
		"token: a: SECRET\n",
		"token: \"SECRET\n",
		"token: \"\\SECRET\"\n",
		"token: a\nSECRET\nname: b\n",
		"token: [SECRET\nname: b\n",
		"token: a\n---\nSECRET: b\n",
		"token: |\n  SECRET\n",
		"token: SECRET\x7f\n",
		"{SECRET: a}: b\n",
		"SECRET\n",
		"- SECRET\n",
	} {
		said := func(secret string) string {
			_, err := Read("config.yaml", []byte(strings.ReplaceAll(file, "SECRET", secret)), fields)
			return fmt.Sprint(err)
		}
		if one, other := said("ghp7Qz"), said("z_oB19"); one != other || one == "<nil>" {
			t.Errorf("%q is refused with\n%s\nand with another secret with\n%s", file, one, other)
		}
	}
}

// TestAValueDoesNotShowItsText, nor its key: whoever prints one, alone or in what
// holds it, did not ask for them. A verb that does not fit shows more than %v.
func TestAValueDoesNotShowItsText(t *testing.T) {
	top := read(t, "env: {ghp7Qz: ghp7Qz}\n")
	document, err := json.Marshal(struct{ Kept Value }{top.Inside()[0].Inside()[0]})
	if err != nil {
		t.Fatal(err)
	}
	held := struct{ kept []Value }{top.Inside()[0].Inside()}
	all := []string{string(document)}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%t", "%c"} {
		for _, value := range []any{top, top.Inside()[0].Inside()[0], held, &held.kept[0]} {
			all = append(all, fmt.Sprintf(verb, value))
		}
	}
	for _, shown := range all {
		if !strings.Contains(shown, "config.yaml") || strings.Contains(shown, "ghp7Qz") {
			t.Errorf("it is shown as %s", shown)
		}
	}
}
