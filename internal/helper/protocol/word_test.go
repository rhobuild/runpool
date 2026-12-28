// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package protocol

import (
	"bytes"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// said gives the one line that a word takes.
func said(t *testing.T, w Word) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := Say(&out, w); err != nil {
		t.Fatal(err)
	}
	line := out.Bytes()
	if bytes.Count(line, []byte("\n")) != 1 || !bytes.HasSuffix(line, []byte("\n")) || len(line) > MaxLine {
		t.Fatalf("%d bytes are not one line: %q", len(line), line)
	}
	return line
}

func TestAWordIsHeardAsItWasSaid(t *testing.T) {
	for _, word := range []Word{
		{Word: Ready, Runner: "2.339.1"},
		{Word: Ready, Policy: 1},
		{Word: Lacks, Names: []string{"the program dockerd", "the user runner"}},
		{Word: Failed, Why: "the order names no user"},
		{Word: Busy},
	} {
		if got, err := Hear(said(t, word)); err != nil || !reflect.DeepEqual(got, word) {
			t.Errorf("%+v, %v", got, err)
		}
	}
}

func TestALineThatIsNotWholeIsNoWord(t *testing.T) {
	for _, line := range []string{`{"word":"ready"`, `{"word":"ready"}{}`, `{"runner":"2.339.1"}`} {
		if word, err := Hear([]byte(line)); err == nil {
			t.Errorf("%s is heard as %+v", line, word)
		}
	}
}

// TestWhatIsSaidAlwaysFits: a long reason keeps its two ends, since it says first of what it
// is and last why, and of many names the first ones are told.
func TestWhatIsSaidAlwaysFits(t *testing.T) {
	for name, text := range map[string]string{
		"what takes six bytes":      strings.Repeat("<", MaxLine),
		"a character of four bytes": "xxxxxxxx" + strings.Repeat("😀", MaxLine) + "x", // no cut is between two of them
	} {
		for _, word := range []Word{{Word: Failed, Why: text}, {Word: Lacks, Names: []string{text}}} {
			line := said(t, word)
			got, err := Hear(line)
			if err != nil {
				t.Fatal(err)
			}
			first, last, cut := strings.Cut(strings.Join(got.Names, "")+got.Why, " (cut) ")
			if !cut || !strings.HasPrefix(text, first) || !strings.HasSuffix(text, last) || len(last) < len(first)-4 || len(line) < MaxLine-12 {
				t.Errorf("%s: %d bytes say %q", name, len(line), line)
			}
		}
	}
	many := make([]string, 1000)
	for i := range many {
		many[i] = fmt.Sprintf("the program number %04d", i)
	}
	got, err := Hear(said(t, Word{Word: Lacks, Names: many}))
	if err != nil {
		t.Fatal(err)
	}
	last := len(got.Names) - 1
	if last < 100 || !slices.Equal(got.Names[:last], many[:last]) || got.Names[last] != fmt.Sprintf("and %d more", len(many)-last) {
		t.Errorf("it says %q", got.Names)
	}
	if err := Say(io.Discard, Word{Word: Ready, Runner: strings.Repeat("<", MaxLine)}); err == nil {
		t.Error("a version that does not fit is said")
	}
}
