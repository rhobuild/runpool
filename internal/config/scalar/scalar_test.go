// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalar

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// reads holds a reader to what each text says, in digits.
func reads[N ~int64](t *testing.T, read func(string) (N, error), texts map[string]int64) {
	t.Helper()
	for text, want := range texts {
		if got, err := read(text); err != nil || int64(got) != want {
			t.Errorf("%q is read as %d, %v; want %d", text, got, err, want)
		}
	}
}

// refuses holds a reader to the reason why it takes none of the texts.
func refuses[V comparable](t *testing.T, read func(string) (V, error), why error, texts ...string) {
	t.Helper()
	var nothing V
	for _, text := range texts {
		if got, err := read(text); !errors.Is(err, why) || got != nothing {
			t.Errorf("%q is read as %v, %v; want it refused with %v", text, got, err, why)
		}
	}
}

// TestASizeHasOneUnit: 4G is one of two sizes that differ by 7 %, and which one
// depends on the program.
func TestASizeHasOneUnit(t *testing.T) {
	reads(t, ParseSize, map[string]int64{
		"0B": 0, "0GiB": 0, "1B": 1, "1KiB": 1024, "3MiB": 3 * 1024 * 1024, "4GiB": 4294967296, "2TiB": 2199023255552,
	})
	refuses(t, ParseSize, errUnit, "4g", "4G", "4GB", "4Gi", "4gib", "4GIB", "4b", "4k", "4m")
	refuses(t, ParseSize, errSize, "4 GiB", "4GiB ", "4096", "0", "", "GiB", "4GiB3MiB", "+4GiB", "1_000B", "1,000B", "0x10", "1e3", "-", "-GiB")
	refuses(t, ParseSize, errNotASCII, "٤GiB", "4Gi\u0412", "4\u00a0GiB")
	refuses(t, ParseSize, errZeroFirst, "010GiB")
	refuses(t, ParseSize, errNegative, "-4GiB")
}

// TestANumberIsWrittenAsItIsRead, so that a refusal says it as the file would.
func TestANumberIsWrittenAsItIsRead(t *testing.T) {
	for _, text := range []string{"0B", "1023B", "1KiB", "1025KiB", "128MiB", "150GiB", "2TiB"} {
		if size, err := ParseSize(text); err != nil || size.String() != text {
			t.Errorf("%s is written as %s, %v", text, size, err)
		}
	}
	for _, text := range []string{"0", "0.5", "1.001", "10", "0.000000001"} {
		if processors, err := ParseProcessors(text); err != nil || processors.String() != text {
			t.Errorf("%s is written as %s, %v", text, processors, err)
		}
	}
}

// TestNoByteIsRounded: a program that makes a float of a size reads 1.5B as one.
func TestNoByteIsRounded(t *testing.T) {
	refuses(t, ParseSize, errSize, "0.5", "0.5GiB", "1.5B", "0.0B")
}

// TestProcessorsAreExact to the last billionth, which the float of 1.001 loses.
func TestProcessorsAreExact(t *testing.T) {
	reads(t, ParseProcessors, map[string]int64{
		"0": 0, "0.0": 0, "2": 2_000_000_000, "90": 90_000_000_000, "0.5": 500_000_000, "1.50": 1_500_000_000,
		"1.001": 1_001_000_000, "1.05": 1_050_000_000, "0.000000001": 1,
	})
	refuses(t, ParseProcessors, errProcessors, "0.0000000001", "1,5", "500m", ".5", "2.", "1/2", "1_000", "0x10", "1e3", "+1", " 1", "-", "")
	refuses(t, ParseProcessors, errNotASCII, "2\u066b5")
	refuses(t, ParseProcessors, errZeroFirst, "010", "00.5")
	refuses(t, ParseProcessors, errNegative, "-1", "-0.5", "-.5")
}

// TestATimeSaysItsUnits. A month and a minute have one letter, and 90 has none.
func TestATimeSaysItsUnits(t *testing.T) {
	const second = int64(time.Second)
	reads(t, ParseDuration, map[string]int64{
		"0h": 0, "45s": 45 * second, "90m": 5400 * second, "1h30m": 5400 * second, "1h0m0s": 3600 * second, "1h5s": 3605 * second,
		"720h": 2592000 * second,
	})
	refuses(t, ParseDuration, errTime, "90", "0", "", "1.5h", "1d", "1M", "500ms", "1h 30m", "+1h", "30m1h", "1h1h", "1e3", "1_000s", "-h", "month05")
	refuses(t, ParseDuration, errNotASCII, "1\u04bb")
	refuses(t, ParseDuration, errZeroFirst, "010m", "1h05m", "1m05s")
	refuses(t, ParseDuration, errNegative, "-1h")
}

// TestAWholeNumberIsItsDigits: a library of YAML makes 8 of 010, 16 of 0x10 and
// 1000 of 1e3.
func TestAWholeNumberIsItsDigits(t *testing.T) {
	reads(t, ParseWhole, map[string]int64{"0": 0, "90": 90, "1024": 1024})
	refuses(t, ParseWhole, errWhole, "1_000", "1,000", "1.000", "0x10", "0o10", "1e3", "0.5", "1.9", "2.0", "+1", "1 ", "1\n", "yes", "-abc", "")
	refuses(t, ParseWhole, errNotASCII, "٤", "\u22121")
	refuses(t, ParseWhole, errZeroFirst, "010", "00")
	refuses(t, ParseWhole, errNegative, "-1")
}

// TestYesIsTrueAlone: YAML 1.1 reads yes, on and y as true, and YAML 1.2 as texts.
func TestYesIsTrueAlone(t *testing.T) {
	for text, want := range map[string]bool{"true": true, "false": false} {
		if got, err := ParseBool(text); err != nil || got != want {
			t.Errorf("%q is read as %t, %v", text, got, err)
		}
	}
	refuses(t, ParseBool, errBool, "yes", "no", "on", "off", "y", "n", "True", "TRUE", "1", "0", "-1", "")
	refuses(t, ParseBool, errNotASCII, "tru\u0435")
}

// TestNothingPassesItsLimit: the most of each is read, and what is one over it is
// refused, as is what an int64 does not hold.
func TestNothingPassesItsLimit(t *testing.T) {
	huge := strings.Repeat("9", 40)
	t.Run("size", func(t *testing.T) {
		reads(t, ParseSize, map[string]int64{"1024TiB": 1 << 50, "1125899906842624B": 1 << 50})
		refuses(t, ParseSize, errMostSize, "1025TiB", "1125899906842625B", "8388608TiB", "16777217TiB", huge+"B")
	})
	t.Run("processors", func(t *testing.T) {
		reads(t, ParseProcessors, map[string]int64{"1000000": 1e15, "1000000.000000000": 1e15})
		refuses(t, ParseProcessors, errMostProcessors, "1000000.000000001", "18446744074", huge)
	})
	t.Run("time", func(t *testing.T) {
		reads(t, ParseDuration, map[string]int64{"87600h": 315_360_000e9, "87599h60m": 315_360_000e9})
		refuses(t, ParseDuration, errMostTime, "87600h1s", "2562048h", huge+"s")
	})
	t.Run("whole", func(t *testing.T) {
		reads(t, ParseWhole, map[string]int64{"999999999999999": 1e15 - 1})
		refuses(t, ParseWhole, errMostWhole, "1000000000000000", huge)
	})
	for refusal, want := range map[error]string{
		errMostSize:       "it is over 1024TiB, the largest size that is read",
		errMostProcessors: "it is over 1000000, the most processors that are read",
		errMostTime:       "it is over 87600h, the longest time that is read",
		errMostWhole:      "it is over 999999999999999, the largest number that is read",
	} {
		if got := refusal.Error(); got != want {
			t.Errorf("a limit is told as %q; want %q", got, want)
		}
	}
}

// TestAZeroIsRefusedWhereItMeansNothing, and what was refused keeps its reason.
func TestAZeroIsRefusedWhereItMeansNothing(t *testing.T) {
	memory := Positive(ParseSize)
	reads(t, memory, map[string]int64{"1B": 1})
	refuses(t, memory, errZero, "0B", "0GiB")
	refuses(t, memory, errUnit, "0G")
	refuses(t, Positive(ParseProcessors), errZero, "0", "0.0")
	refuses(t, Positive(ParseDuration), errZero, "0h", "0h0m0s")
	refuses(t, Positive(ParseWhole), errZero, "0")
}

// TestNoRefusalRepeatsItsText: a token may stand in the wrong field, and what is
// said of it is the same as of another one. The two have no character in the same
// place, so a single one would be seen.
func TestNoRefusalRepeatsItsText(t *testing.T) {
	why := func(_ any, err error) string { return fmt.Sprint(err) }
	for name, read := range map[string]func(string) string{
		"size":       func(text string) string { return why(ParseSize(text)) },
		"processors": func(text string) string { return why(ParseProcessors(text)) },
		"time":       func(text string) string { return why(ParseDuration(text)) },
		"whole":      func(text string) string { return why(ParseWhole(text)) },
		"yes or no":  func(text string) string { return why(ParseBool(text)) },
	} {
		for _, text := range []string{"SECRET", "4SECRET", "-SECRET", "0.SECRET", "010SECRET", "4GiBSECRET", "1hSECRET", "trueSECRET"} {
			one, other := read(strings.ReplaceAll(text, "SECRET", "ghpQz")), read(strings.ReplaceAll(text, "SECRET", "zoBhk"))
			if one != other || one == "<nil>" {
				t.Errorf("as a %s, %q is told as %q, and with another secret as %q", name, text, one, other)
			}
		}
	}
}
