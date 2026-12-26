// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"
)

// said is what a container writes, one piece at a time, each after its pause.
type said []struct {
	after time.Duration
	text  string
}

func (s *said) Read(p []byte) (int, error) {
	if len(*s) == 0 {
		return 0, io.EOF
	}
	<-time.After((*s)[0].after)
	n := copy(p, (*s)[0].text)
	if (*s)[0].text = (*s)[0].text[n:]; (*s)[0].text == "" {
		*s = (*s)[1:]
	} else {
		(*s)[0].after = 0
	}
	return n, nil
}

func TestWhatIsOverTheBoundIsDropped(t *testing.T) {
	window := Bound{Line: 20, Bytes: 50, Every: 10 * time.Minute}
	whole := Bound{Line: 20, Bytes: 50}
	long := strings.Repeat("a", 20)  // with its end it has one byte too many
	fits := strings.Repeat("b", 19)  // with its end it has as many as it may
	third := strings.Repeat("c", 10) // it does not fit after two of those
	for _, test := range []struct {
		name    string
		bound   Bound
		said    said
		want    []string
		dropped int64
	}{
		{"all of it fits", window, said{{0, "one\n\ntwo\n"}}, []string{"one", "", "two"}, 0},
		{"a line comes in pieces", window, said{{0, "o"}, {time.Second, "ne\nt"}, {time.Second, "wo\n"}}, []string{"one", "two"}, 0},
		{"a line is as long as it may be", window, said{{0, fits + "\n"}}, []string{fits}, 0},
		{"a limit of a few bytes", Bound{Line: 4, Bytes: 50}, said{{0, "four\nsix\n"}}, []string{"six"}, 5},
		{"a line is too long", window, said{{0, "one\n" + long + "\ntwo\n"}}, []string{"one", "two"}, 21},
		{"the end of a long line reads as another", window, said{{0, long + long}, {time.Second, "busy\ntwo\n"}}, []string{"two"}, 45},
		{"a long line ends in the next window", window, said{{0, "one\n" + long}, {time.Hour, "busy\ntwo\n"}}, []string{"one", "two"}, 25},
		{"the last line has no end", window, said{{0, "one\ntw"}}, []string{"one"}, 2},
		{"more than a window takes", window, said{{0, fits + "\n" + fits + "\n" + third + "\n"}}, []string{fits, fits}, 11},
		{"exactly what a window takes", window, said{{0, fits + "\n" + fits + "\n" + third[1:] + "\n"}}, []string{fits, fits, third[1:]}, 0},
		{"a window that is over", window, said{{0, fits + "\n" + fits + "\n" + third + "\n"}, {10 * time.Minute, third + "\n"}}, []string{fits, fits, third}, 11},
		{"a window that is not over", window, said{{0, fits + "\n" + fits + "\n"}, {10*time.Minute - 1, third + "\n"}}, []string{fits, fits}, 11},
		{"a window begins with its first line", window, said{{9 * time.Minute, fits + "\n" + fits + "\n"}, {9 * time.Minute, third + "\n"}}, []string{fits, fits}, 11},
		{"the whole read has one window", whole, said{{0, fits + "\n" + fits + "\n"}, {24 * time.Hour, third + "\n"}}, []string{fits, fits}, 11},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var got []string
				dropped, err := Lines(&test.said, test.bound, func(line []byte) { got = append(got, string(line)) })
				if err != nil || dropped != test.dropped || !slices.Equal(got, test.want) {
					t.Errorf("it gave %q and dropped %d, %v; want %q and %d", got, dropped, err, test.want, test.dropped)
				}
			})
		})
	}
}

func TestEachReadHasALimit(t *testing.T) {
	for _, bound := range []Bound{{}, {Line: 20}, {Bytes: 50}, {Line: -1, Bytes: 50}, {Line: 20, Bytes: 50, Every: -1}} {
		text := strings.NewReader("one\n")
		_, err := Lines(text, bound, func(line []byte) { t.Errorf("with %+v it gave %q", bound, line) })
		if err == nil || text.Len() != 4 {
			t.Errorf("with %+v it read %d bytes, %v", bound, 4-text.Len(), err)
		}
	}
}

// breaks gives an error once, and then the end.
type breaks struct{ err error }

func (b *breaks) Read([]byte) (n int, err error) {
	err, b.err = b.err, io.EOF
	return 0, err
}

func TestAReadThatBreaksSaysSo(t *testing.T) {
	for name, broken := range map[string]error{
		"an error":                errors.New("the engine went away"),
		"an end inside an error":  fmt.Errorf("the engine went away: %w", io.EOF),
		"an error of its buffer":  bufio.ErrBufferFull,
		"an end that comes early": io.ErrUnexpectedEOF,
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			dropped, err := Lines(io.MultiReader(strings.NewReader("one\ntw"), &breaks{broken}), Bound{Line: 20, Bytes: 50},
				func(line []byte) { got = append(got, string(line)) })
			if !errors.Is(err, broken) || dropped != 2 || !slices.Equal(got, []string{"one"}) {
				t.Errorf("it gave %q and dropped %d, %v", got, dropped, err)
			}
		})
	}
}

func FuzzLines(f *testing.F) {
	f.Add([]byte("one\ntwo\n"), uint8(8), uint8(80))
	f.Add([]byte("a line with too much\nbusy\n"), uint8(16), uint8(80))
	f.Add([]byte("one\ntwo\nthree\nfour"), uint8(20), uint8(9))
	f.Add([]byte("\n\n\n"), uint8(1), uint8(2))
	f.Fuzz(func(t *testing.T, text []byte, line, all uint8) {
		bound := Bound{Line: int(line) + 1, Bytes: int(all) + 1}
		rest, given := bytes.SplitAfter(text, []byte("\n")), 0
		dropped, err := Lines(iotest.OneByteReader(bytes.NewReader(text)), bound, func(got []byte) {
			given += len(got) + 1
			// Each is a line of the text, and comes after the one before.
			at := slices.IndexFunc(rest, func(one []byte) bool { return bytes.Equal(one, append(bytes.Clone(got), '\n')) })
			if at < 0 || len(got)+1 > bound.Line || given > bound.Bytes {
				t.Fatalf("%q with %+v gave %q, after %d bytes in all", text, bound, got, given)
			}
			rest = rest[at+1:]
		})
		if err != nil || int(dropped)+given != len(text) {
			t.Errorf("%q with %+v gave %d bytes and dropped %d, %v", text, bound, given, dropped, err)
		}
	})
}
