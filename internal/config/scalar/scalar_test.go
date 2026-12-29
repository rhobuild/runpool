// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalar

import (
	"strings"
	"testing"
	"time"
)

// reads holds a reader to what each text says, in digits, or to the reason why it takes none of it. The
// very reason is compared, since one that was made from the text could show a secret.
func reads[N ~int64](t *testing.T, read func(string) (N, error), texts map[string]int64, refused map[string]error) {
	t.Helper()
	for text, want := range texts {
		if got, err := read(text); err != nil || int64(got) != want {
			t.Errorf("%q is read as %d, %v; want %d", text, got, err, want)
		}
	}
	for text, why := range refused {
		if got, err := read(text); err != why || got != 0 { //nolint:errorlint // the same one, and none around it
			t.Errorf("%q is read as %d, %v; want it refused with %v", text, got, err, why)
		}
	}
}

// huge is what no int64 holds.
var huge = strings.Repeat("9", 40)

// TestASizeHasOneUnit: 4G is one of two sizes that differ by 7 %, and which one depends on the program.
func TestASizeHasOneUnit(t *testing.T) {
	reads(t, ParseSize, map[string]int64{"0B": 0, "1KiB": 1024, "3MiB": 3 << 20, "4GiB": 4 << 30, "1024TiB": 1 << 50, "1125899906842624B": 1 << 50},
		map[string]error{
			"4G": errUnit, "4gib": errUnit,
			"4096": errSize, "4 GiB": errSize, "1.5GiB": errSize, "": errSize,
			"4Gi\u0412": errNotASCII, "010GiB": errZeroFirst, "-4GiB": errNegative,
			"1025TiB": ErrMostSize, "1125899906842625B": ErrMostSize, huge + "B": ErrMostSize,
		})
	reads(t, Positive(ParseSize), map[string]int64{"1B": 1}, map[string]error{"0GiB": errZero, "0G": errUnit})
}

// TestProcessorsAreExact to the last billionth, which the float of 1.001 loses.
func TestProcessorsAreExact(t *testing.T) {
	reads(t, ParseProcessors, map[string]int64{"0": 0, "2": 2e9, "1.50": 15e8, "1.001": 1_001_000_000, "0.000000001": 1, "1000000": 1e15},
		map[string]error{
			"0.0000000001": errProcessors, "1,5": errProcessors, "500m": errProcessors, ".5": errProcessors, "": errProcessors,
			"2\u066b5": errNotASCII, "010": errZeroFirst, "-.5": errNegative,
			"1000000.000000001": errMostProcessors, huge: errMostProcessors,
		})
}

// TestATimeSaysItsUnits. A month and a minute have one letter, and 90 has none.
func TestATimeSaysItsUnits(t *testing.T) {
	const second = int64(time.Second)
	reads(t, ParseDuration, map[string]int64{"0h": 0, "45s": 45 * second, "1h30m": 5400 * second, "87600h": 315_360_000 * second},
		map[string]error{
			"90": errTime, "": errTime, "1.5h": errTime, "1d": errTime, "30m1h": errTime,
			"1\u04bb": errNotASCII, "1h05m": errZeroFirst, "-1h": errNegative,
			"87600h1s": errMostTime, huge + "s": errMostTime,
		})
}

// TestAWholeNumberIsItsDigits: a library of YAML makes 8 of 010, 16 of 0x10 and 1000 of 1e3.
func TestAWholeNumberIsItsDigits(t *testing.T) {
	reads(t, ParseWhole, map[string]int64{"0": 0, "1024": 1024, "999999999999999": 1e15 - 1},
		map[string]error{
			"1_000": errWhole, "0x10": errWhole, "1e3": errWhole, "2.0": errWhole, "1\n": errWhole, "": errWhole,
			"\u22121": errNotASCII, "010": errZeroFirst, "-1": errNegative, "1000000000000000": errMostWhole, huge: errMostWhole,
		})
}

// TestYesIsTrueAlone: YAML 1.1 reads yes, on and y as true, and YAML 1.2 as texts.
func TestYesIsTrueAlone(t *testing.T) {
	for text, want := range map[string]struct {
		yes bool
		why error
	}{"true": {true, nil}, "false": {false, nil}, "yes": {false, errBool}, "True": {false, errBool}, "": {false, errBool}, "tru\u0435": {false, errNotASCII}} {
		if got, err := ParseBool(text); got != want.yes || err != want.why { //nolint:errorlint // the same one, and none around it
			t.Errorf("%q is read as %t, %v", text, got, err)
		}
	}
}

// TestANumberIsWrittenAsItIsRead, so that a refusal says it as the file would.
func TestANumberIsWrittenAsItIsRead(t *testing.T) {
	for _, text := range []string{"0B", "1023B", "1025KiB", "150GiB", "2TiB"} {
		if size, err := ParseSize(text); err != nil || size.String() != text {
			t.Errorf("%s is written as %s, %v", text, size, err)
		}
	}
	for _, text := range []string{"0", "0.5", "1.001", "10"} {
		if processors, err := ParseProcessors(text); err != nil || processors.String() != text {
			t.Errorf("%s is written as %s, %v", text, processors, err)
		}
	}
}
