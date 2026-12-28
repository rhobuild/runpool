// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package protocol

import (
	"bytes"
	"errors"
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

// TestAWordThatNobodyGetsIsAnError, since a helper that could not say ready
// would wait for a credential that nobody sends.
func TestAWordThatNobodyGetsIsAnError(t *testing.T) {
	reader, writer := io.Pipe()
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Say(writer, Word{Word: Ready, Runner: "2.339.1"}); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("it is said with %v", err)
	}
}

func TestALineThatIsNotWholeIsNoWord(t *testing.T) {
	for _, line := range []string{`{"word":"ready"`, `{"word":"ready"}{}`, `{"word":"ready","runner":2}`} {
		if word, err := Hear([]byte(line)); err == nil {
			t.Errorf("%s is heard as %+v", line, word)
		}
	}
}

func TestWhatIsSaidAlwaysFits(t *testing.T) {
	many := make([]string, 1000)
	for i := range many {
		many[i] = fmt.Sprintf("the program number %04d", i)
	}
	long := strings.Repeat("<", MaxLine) // JSON writes it with six bytes
	empty := len(said(t, Word{Word: Failed, Why: "x"})) - 1
	full := strings.Repeat("x", MaxLine-empty)

	t.Run("a line that is full is whole", func(t *testing.T) {
		if got, err := Hear(said(t, Word{Word: Failed, Why: full})); err != nil || got.Why != full {
			t.Errorf("it is heard with %d bytes of %d, %v", len(got.Why), len(full), err)
		}
	})
	for name, text := range map[string]string{
		"one byte more": "a" + full[2:] + "bc", "what takes six bytes": long,
		"a character of four bytes": "xxxxxxxx" + strings.Repeat("😀", MaxLine) + "x", // no cut is between two of them
	} {
		t.Run(name, func(t *testing.T) {
			for _, word := range []Word{{Word: Failed, Why: text}, {Word: Lacks, Names: []string{text}}} {
				line := said(t, word)
				got, err := Hear(line)
				if err != nil {
					t.Fatal(err)
				}
				// A reason says first of what it is, and last why.
				first, last, cut := strings.Cut(strings.Join(got.Names, "")+got.Why, " (cut) ")
				if !cut || !strings.HasPrefix(text, first) || !strings.HasSuffix(text, last) || len(last) < len(first)-4 || len(line) < MaxLine-12 {
					t.Errorf("%d bytes say %q", len(line), line)
				}
				if len(word.Names) > 0 && word.Names[0] != text {
					t.Errorf("the name of the caller became %q", word.Names[0])
				}
			}
		})
	}
	t.Run("many names", func(t *testing.T) {
		names := slices.Clone(many)
		line := said(t, Word{Word: Lacks, Names: names})
		if !slices.Equal(names, many) {
			t.Error("the names of the caller changed")
		}
		got, err := Hear(line)
		if err != nil {
			t.Fatal(err)
		}
		last := len(got.Names) - 1
		if !reflect.DeepEqual(got.Names[:last], many[:last]) || got.Names[last] != fmt.Sprintf("and %d more", len(many)-last) {
			t.Errorf("it says %q", got.Names)
		}
		if room := MaxLine - len(line); room > len(many[0])+3 {
			t.Errorf("%d bytes are free, and a name takes %d", room, len(many[0])+3)
		}
	})
	t.Run("a long name before others", func(t *testing.T) {
		got, err := Hear(said(t, Word{Word: Lacks, Names: append([]string{long}, many...)}))
		if err != nil || len(got.Names) != 2 || !strings.HasPrefix(got.Names[0], "<") || got.Names[1] != "and 1000 more" {
			t.Errorf("it says %q, %v", got.Names, err)
		}
	})
	t.Run("a version is never cut", func(t *testing.T) {
		var out bytes.Buffer
		if err := Say(&out, Word{Word: Ready, Runner: long}); err == nil || out.Len() > 0 {
			t.Errorf("%d bytes are said, %v", out.Len(), err)
		}
	})
}

func FuzzHear(f *testing.F) {
	for _, seed := range []string{
		`{"word":"ready","runner":"2.339.1"}`, `{"word":""}`, `{"names":["a"]}`, `[]`, `null`, ``, `{"word":"busy","new":1}`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		if word, err := Hear(line); err == nil && word.Word == "" {
			t.Errorf("%q was heard as a word with no name", line)
		}
	})
}
