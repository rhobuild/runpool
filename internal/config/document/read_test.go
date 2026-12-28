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

// refuses asks for the whole text of a refusal, so nothing of the file is in it: a token may stand in
// any place of one.
func refuses(t *testing.T, file string, want ...string) {
	t.Helper()
	_, err := Read("config.yaml", []byte(file), fields)
	if problems, is := errors.AsType[Problems](err); !is || err.Error() != strings.Join(want, "\n") {
		t.Errorf("%.80q is refused with %d problems:\n%v\nand has to be with\n%s", file, len(problems), err, strings.Join(want, "\n"))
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

// TestEachValueHasItsPlace, in characters and not in bytes, its path and what was written there. A mark
// that an editor puts at the start is not of the file.
func TestEachValueHasItsPlace(t *testing.T) {
	const want = `1:1 1:1 "" mapping "" ""
1:1 1:13 "apiVersion" text "apiVersion" "v2"
2:1 3:3 "profiles" list "profiles" ""
3:5 3:5 "profiles[0]" mapping "" ""
3:5 3:11 "profiles[0].name" text "name" "añb"
4:5 5:7 "profiles[0].env" mapping "env" ""
5:7 5:12 "profiles[0].env.?" text "MÁS" "010"
6:5 6:5 "profiles[1]" mapping "" ""
6:6 6:14 "profiles[1].labels" list "labels" ""
6:15 6:15 "profiles[1].labels[0]" text "" "é"
6:18 6:18 "profiles[1].labels[1]" text "" "1.9"
`
	if got := whole(read(t, "\ufeffapiVersion: v2\nprofiles:\n  - name: añb\n    env:\n      MÁS: 010\n  - {labels: [é, 1.9]}\n")); got != want {
		t.Errorf("it is read as\n%s\nand has to be\n%s", got, want)
	}
}

// TestNothingIsNotAnEmptyText: a field that says nothing was forgotten, and one that says "" was not.
func TestNothingIsNotAnEmptyText(t *testing.T) {
	for written, want := range map[string]Kind{"": Nothing, " null": Nothing, " ~": Nothing, ` ""`: Text, ` "null"`: Text, " []": List} {
		if got := read(t, "memory:"+written+"\n").Inside()[0]; got.Kind() != want {
			t.Errorf("memory:%s is %s; want %s", written, got.Kind(), want)
		}
	}
}

// TestOnlyPlainYAML: each of these is a value that is not where it is read, or one that nobody sees.
func TestOnlyPlainYAML(t *testing.T) {
	const unseenHere = "a character here is one that nobody sees"
	for file, want := range map[string]string{
		"name: &a b\nmemory: *a\n":               "config.yaml:1:7: name: " + another + "\nconfig.yaml:2:9: memory: " + another,
		"name: *ghp7Qz\n":                        "config.yaml:1:7: " + another,
		"name: &\n":                              "config.yaml:1:7: " + another,
		"&a name: b\n":                           "config.yaml:1:1: name: " + another,
		"env:\n  <<: {name: a}\n":                "config.yaml:2:3: env.?: it is a merge key: write the fields themselves",
		"memory: !!int 1\n":                      "config.yaml:1:9: memory: " + typed,
		"memory: ! 1\n":                          "config.yaml:1:9: memory: " + typed,
		"memory: !ghp7Qz!b 1\n":                  "config.yaml:1:9: " + typed,
		"memory: !<ghp7Qz 1\n":                   "config.yaml:1:9: " + typed,
		"name: a\n---\nghp7Qz: b\n":              "config.yaml:2:1: a second document begins here, and a file has one",
		"name: a\n---\nname: [\n":                "config.yaml:4:1: a value is missing here",
		"? [a, b]\n: c\n":                        "config.yaml:1:3: ?: a key has to be one text",
		"name: a\n# caf\xe9\n":                   "config.yaml:2:6: a character here is not UTF-8",
		"é:\t日\x7f\n":                            "config.yaml:1:5: " + unseenHere,
		"name: a\u2028memory: 1\n":               "config.yaml:1:8: " + unseenHere,
		"name: a\rmemory: 1\n":                   "config.yaml:1:8: " + unseenHere,
		"# a\ufeff\n#name: a\nmemory: 1\n":       "config.yaml:1:4: " + unseenHere, // with it the library drops a letter of the next line
		"name: a # \u202eb\n":                    "config.yaml:1:11: " + unseenHere,
		"name: a # \u2069b\n":                    "config.yaml:1:11: " + unseenHere,
		"name: a\u00a0# b\n":                     "config.yaml:1:7: name: " + unseen,
		"env:\n\u00a0\u00a0a: 1\n":               "config.yaml:2:1: ?: " + unseen,
		"name: a\u200bb\n":                       "config.yaml:1:7: name: " + unseen,
		"name: \u3164\n":                         "config.yaml:1:7: name: " + unseen,
		"name: a\ufe0f\n":                        "config.yaml:1:7: name: " + unseen,
		"name: \u2800\n":                         "config.yaml:1:7: name: " + unseen,
		`name: "a\x07"`:                          "config.yaml:1:7: name: " + unseen,
		"name: a\nmemory: 1\n\"name\": ghp7Qz\n": "config.yaml:3:1: name: it is here again, and the first is on line 1",
	} {
		refuses(t, file, want)
	}
	if got := read(t, "---\r\nname:\t'é * & ! <<'\r\n...\r\n").Inside()[0].Text(); got != "é * & ! <<" {
		t.Errorf("a plain file with the lines of Windows is read as %q", got)
	}
	const seen = "ñ é 日本 👩 \ue000"
	if got := read(t, "name: "+seen+" # a\u00a0: \u26a0\ufe0f \U0001f469\u200d\U0001f4bb\n").Inside()[0].Text(); got != seen {
		t.Errorf("a text that shows, before a comment with what does not, is read as %q", got)
	}
}

// TestAFileHasLimits, and one that is at a limit is read.
func TestAFileHasLimits(t *testing.T) {
	nested := func(levels int) string { // the mapping is one, and so is the text
		return "name: " + strings.Repeat("[", levels-2) + "a" + strings.Repeat("]", levels-2)
	}
	read(t, "name: "+strings.Repeat("a", 1<<20-6))
	refuses(t, "name: "+strings.Repeat("a", 1<<20-5), "config.yaml: it has more than 1048576 bytes")
	read(t, nested(32))
	refuses(t, nested(33), "config.yaml:1:38: name"+strings.Repeat("[0]", 31)+": it goes deeper than 32 levels")
	refuses(t, nested(20_000), "config.yaml:1:10007: it goes deeper than 32 levels") // by the library
	refuses(t, strings.Repeat("- ", 20_000)+"a\n", "config.yaml:1:20001: it goes deeper than 32 levels")
	read(t, "labels: ["+strings.Repeat("a,", 19_998)+"]") // the mapping and the list are two values
	refuses(t, "labels: ["+strings.Repeat("a,", 19_999)+"]", "config.yaml: it has more than 20000 values")
}

// TestAnErrorSaysAHundredProblems, and how many are left. All of them are in it.
func TestAnErrorSaysAHundredProblems(t *testing.T) {
	_, err := Read("config.yaml", []byte(strings.Repeat("name: a\n", 103)), fields)
	problems, _ := errors.AsType[Problems](err)
	if len(problems) != 102 || strings.Count(err.Error(), "\n") != 100 || !strings.HasSuffix(err.Error(), "\nand 2 more") {
		t.Errorf("102 keys that are repeated are %d problems, told as\n%v", len(problems), err)
	}
}

// TestABrokenFileNamesItsLine, and what is wrong there in words of ours: those of the library may have a
// text of the file.
func TestABrokenFileNamesItsLine(t *testing.T) {
	const field = "it has to begin with a field, which has a colon and a space after its name"
	for file, want := range map[string]string{
		"name: a\nghp7Qz\nenv:\n":  "2:1: a key begins here with no colon and space after it",
		"é: a: ghp7Qz\n":           "1:5: a colon does not go here: put a text that has one in quotes, or indent the line as those above",
		"env:\n    a: 1\n  b: 2\n": "3:3: a key has to stand here, in line with those above",
		"env: {a: 1\n":             "2:1: a comma or the end is missing before this, in the list or mapping that begins on line 1",
		"\ufeffa: b\nlabels: [é":   "2:11: a comma or the end is missing before this, in the list or mapping that begins on line 2",
		"labels: [a, , b]\n":       "1:13: a value is missing here",
		"name: 'ghp7Qz\n":          "1:7: a quote opens here and is never closed",
		`name: "C:\dir"`:           `1:10: a \ here begins nothing: put a text that has one in single quotes`,
		"env:\n\ta: 1\n":           "2:1: no text begins with this character: put it in quotes or, if it is a tab, indent with spaces",
		"env:\n  a: 1\n\tb: 2\n":   "3:1: a tab stands here, and only spaces indent a line",
		"name: a\n--- [b]#c\n":     "2:8: it cannot be read as YAML from here",
		"---\n":                    "2:1: " + field,
		"ghp7Qz\n":                 "1:1: " + field,
		"- name: a\n":              "1:1: " + field,
	} {
		refuses(t, file, "config.yaml:"+want)
	}
	refuses(t, "# a note\n", "config.yaml: "+empty)
	if _, what := broken(yaml.NewLoadError(yaml.ParserStage, "found ghp7Qz", yaml.Mark{Line: 3}, nil)); what != "it cannot be read as YAML from here" {
		t.Errorf("an error of the library with other words is told with %q", what)
	}
}

// TestAWrongFormHidesNoField: whoever judges the fields does it in the same turn, and gets nothing of a
// file that was not read whole or that has no fields.
func TestAWrongFormHidesNoField(t *testing.T) {
	top, err := Read("config.yaml", []byte("name: &a b\nmemory: 1\n"), fields)
	if inside := top.Inside(); err == nil || len(inside) != 2 || inside[1].Text() != "1" {
		t.Errorf("it gives %+v with the error %v", inside, err)
	}
	for _, file := range []string{"name: [\n", "name: " + strings.Repeat("[", 40) + strings.Repeat("]", 40), "&a [b]\n"} {
		if top, err := Read("config.yaml", []byte(file), fields); err == nil || top.Kind() != Nothing || top.Inside() != nil {
			t.Errorf("%q gives %s with the error %v", file, top.Kind(), err)
		}
	}
}

// TestAValueDoesNotShowItsText, nor its key: whoever prints one, alone or in what holds it, did not ask
// for them. A verb that does not fit shows more than %v.
func TestAValueDoesNotShowItsText(t *testing.T) {
	inside := read(t, "env: {ghp7Qz: ghp7Qz}\n").Inside()[0].Inside()
	document, err := json.Marshal(inside)
	if err != nil {
		t.Fatal(err)
	}
	shown := string(document)
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%d"} {
		shown += fmt.Sprintf(verb+verb, inside[0], struct{ kept *Value }{&inside[0]})
	}
	if !strings.Contains(shown, "config.yaml") || strings.Contains(shown, "ghp7Qz") {
		t.Errorf("it is shown as %s", shown)
	}
}
