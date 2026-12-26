// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package result

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var asked = []Asked{{Name: "one", What: "it holds"}, {Name: "two", What: "it is told", Told: true}}

func TestOnlyAWholeResultPasses(t *testing.T) {
	good := []Line{{"one", Yes, "seen"}, {"two", Told, "a fact"}}
	change := func(at int, line Line) []Line {
		lines := slices.Clone(good)
		lines[at] = line
		return lines
	}
	for _, test := range []struct {
		name            string
		lines           []Line
		passes, partial bool
	}{
		{"whole", good, true, false},
		{"nothing", nil, false, true},
		{"a line is missing", good[:1], false, true},
		{"one does not hold", change(0, Line{"one", No, "it broke"}), false, false},
		{"one had no control", change(0, Line{"one", Unjudged, "nothing arrived"}), false, true},
		{"a fact was not told", change(1, Line{"two", Unjudged, "it did not run"}), false, true},
		{"a question is answered with a fact", change(0, Line{"one", Told, "seen"}), false, true},
		{"it says yes to nothing", change(0, Line{"one", Yes, " "}), false, true},
		{"a line stands twice", append(slices.Clone(good), good[0]), false, false},
		{"nobody asked for one", append(slices.Clone(good), Line{"three", Yes, "seen"}), false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if v := Judge(asked, test.lines); v.Passes() != test.passes || v.Partial != test.partial {
				t.Errorf("%+v", v)
			}
		})
	}
}

func TestNoControlIsNoAnswer(t *testing.T) {
	for _, test := range []struct {
		err  error
		want string
	}{
		{nil, Yes},
		{errors.New("it broke"), No},
		{fmt.Errorf("nothing arrived: %w", ErrNoControl), Unjudged},
	} {
		if got := Of("one", "seen", test.err); got.Answer != test.want || got.Detail == "" {
			t.Errorf("%v gives %+v", test.err, got)
		}
	}
}

func TestEverythingIsAskedOnce(t *testing.T) {
	names := make(map[string]bool)
	for _, one := range All() {
		if names[one.Name] || one.What == "" {
			t.Errorf("%+v is asked again, or for nothing", one)
		}
		names[one.Name] = true
	}
}

func TestLinesAreReadAsTheyWereKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lines")
	want := []Line{{"one", Yes, "seen"}, {"two", Told, "a\nfact"}}
	for _, line := range want { // Each by a file of its own, as the jobs do.
		file, err := Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(file.Write(line), file.Close()); err != nil {
			t.Fatal(err)
		}
	}
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		text  string
		lines []Line
		taken bool
	}{
		"whole":           {string(text), want, true},
		"with a cut line": {string(text) + `{"name":"th`, want, true},
		"with no line":    {string(text) + "hello\n", nil, false},
	} {
		if err := os.WriteFile(path, []byte(test.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := Read[Line](path); !slices.Equal(got, test.lines) || (err == nil) != test.taken {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestTheTableShowsWhatIsMissing(t *testing.T) {
	table := Table(asked, []Line{{"two", Told, "a | b\nc"}})
	for _, row := range []string{"| `one`: it holds | missing |  |\n", "| `two`: it is told | told | a \\| b c |\n"} {
		if !strings.Contains(table, row) {
			t.Errorf("%q is not in\n%s", row, table)
		}
	}
}
