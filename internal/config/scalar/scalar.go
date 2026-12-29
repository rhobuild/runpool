// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package scalar reads the text of one field of the configuration, which YAML
// calls a scalar: a size, a number of processors, a time, a whole number, or yes
// or no.
//
// Each has one way to be written, which every reader takes alike. What another
// program would read in another way, such as 4G or 010, is refused, and nothing
// is rounded. No refusal repeats the text, since it may be a secret that stands
// in the wrong field.
package scalar

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Size is a number of bytes.
type Size int64

// Processors is a number of processors in billionths, as Docker counts them.
type Processors int64

// The most that each one says, which no machine needs. But for the times, some
// 8,000 of the largest add up to less than an int64 holds.
const (
	MostSize       Size       = 1024 << 40
	mostProcessors Processors = 1_000_000 * 1_000_000_000
	MostTime                  = 10 * 365 * 24 * time.Hour
	mostWhole                 = 999_999_999_999_999
)

// number has no sign, no separator, and no 0 before another digit.
const number = `(0|[1-9][0-9]*)`

var (
	sizeForm       = regexp.MustCompile(`^` + number + `([A-Za-z]+)$`)
	processorsForm = regexp.MustCompile(`^` + number + `(?:\.([0-9]{1,9}))?$`)
	timeForm       = regexp.MustCompile(`^(?:` + number + `h)?(?:` + number + `m)?(?:` + number + `s)?$`)
	wholeForm      = regexp.MustCompile(`^` + number + `$`)
	negative       = regexp.MustCompile(`^-[.0-9]`)
	zeroFirst      = regexp.MustCompile(`(?:^|[0-9][hm])0[0-9]`)
)

var units = map[string]Size{"B": 1, "KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30, "TiB": 1 << 40}

// These are all of the refusals, and none is made from a text that was read.
var (
	errSize       = errors.New("a size is a whole number and its unit, B, KiB, MiB, GiB or TiB, with nothing between them, as in 4GiB")
	errUnit       = errors.New("the unit of a size is B, KiB, MiB, GiB or TiB, since 1G is 1000M for some and 1024M for others")
	errProcessors = errors.New("a number of processors has at most 9 decimals, after a point, as in 2 or 0.5")
	errTime       = errors.New("a time is whole numbers with their units, h, m and s in this order, as in 90m or 1h30m, and a day is 24h")
	errWhole      = errors.New("it has to be a whole number, in digits alone, as in 1024")
	errBool       = errors.New("it has to be true or false, in small letters")

	errNegative  = errors.New("it cannot be less than zero")
	errZero      = errors.New("it has to be more than zero")
	errZeroFirst = errors.New("no number begins with 0 and another digit, since 010 is eight for some: write it without that 0")
	errNotASCII  = errors.New("it has a character that is not ASCII, and may look like one that is: type it again")

	errMostProcessors = fmt.Errorf("it is over %d, the most processors that are read", mostProcessors/1_000_000_000)
	errMostTime       = fmt.Errorf("it is over %dh, the longest time that is read", MostTime/time.Hour)
	errMostWhole      = fmt.Errorf("it is over %d, the largest number that is read", int64(mostWhole))
)

// ErrMostSize is the refusal of a size over MostSize.
var ErrMostSize = fmt.Errorf("it is over %dTiB, the largest size that is read", MostSize>>40)

// String writes a size as ParseSize reads it, by the largest unit that needs no
// fraction.
func (s Size) String() string {
	for _, unit := range []string{"TiB", "GiB", "MiB", "KiB"} {
		if s != 0 && s%units[unit] == 0 {
			return fmt.Sprintf("%d%s", s/units[unit], unit)
		}
	}
	return fmt.Sprintf("%dB", int64(s))
}

// String writes a number of processors as ParseProcessors reads it.
func (p Processors) String() string {
	text := fmt.Sprintf("%d.%09d", p/1_000_000_000, p%1_000_000_000)
	return strings.TrimSuffix(strings.TrimRight(text, "0"), ".")
}

// ParseSize reads a size, as in 4GiB.
func ParseSize(text string) (Size, error) {
	m := sizeForm.FindStringSubmatch(text)
	if m == nil {
		return 0, refusal(text, errSize)
	}
	unit, known := units[m[2]]
	if !known {
		return 0, errUnit
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || n > int64(MostSize/unit) {
		return 0, ErrMostSize
	}
	return Size(n) * unit, nil
}

// ParseProcessors reads a number of processors, as in 2 or 0.5. It moves the point
// by nine places and makes no float, since none is 0.1.
func ParseProcessors(text string) (Processors, error) {
	m := processorsForm.FindStringSubmatch(text)
	if m == nil {
		return 0, refusal(text, errProcessors)
	}
	n, err := strconv.ParseInt(m[1]+m[2]+strings.Repeat("0", 9-len(m[2])), 10, 64)
	if err != nil || Processors(n) > mostProcessors {
		return 0, errMostProcessors
	}
	return Processors(n), nil
}

// ParseDuration reads a time, as in 90m or 1h30m. It takes less than Go does, which
// reads a fraction, a sign, and the units in any order.
func ParseDuration(text string) (time.Duration, error) {
	if text == "" || !timeForm.MatchString(text) {
		return 0, refusal(text, errTime)
	}
	d, err := time.ParseDuration(text) // with this form, its one error is a time that it cannot hold
	if err != nil || d > MostTime {
		return 0, errMostTime
	}
	return d, nil
}

// ParseWhole reads a whole number, as in 1024.
func ParseWhole(text string) (int64, error) {
	if !wholeForm.MatchString(text) {
		return 0, refusal(text, errWhole)
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n > mostWhole {
		return 0, errMostWhole
	}
	return n, nil
}

// ParseBool reads yes or no, as true or false. In YAML 1.1 yes and on say the same
// as true, and in YAML 1.2 they are texts.
func ParseBool(text string) (bool, error) {
	if text != "true" && text != "false" {
		return false, notASCII(text, errBool)
	}
	return text == "true", nil
}

// Positive gives a reader that refuses a zero too, as in Positive(ParseSize). It is
// for a field where none means anything, since the others read a zero as a zero.
func Positive[N ~int64](read func(string) (N, error)) func(string) (N, error) {
	return func(text string) (N, error) {
		n, err := read(text)
		if err == nil && n <= 0 {
			return 0, errZero
		}
		return n, err
	}
}

// refusal says why a text has not the form that it needs. What some programs read
// in another way is told by itself, since whoever wrote it sees nothing wrong.
func refusal(text string, form error) error {
	switch {
	case negative.MatchString(text):
		return errNegative
	case zeroFirst.MatchString(text):
		return errZeroFirst
	}
	return notASCII(text, form)
}

// notASCII is the reason for a text that may look as it has to be and is not, such
// as 4GiB with a letter of Cyrillic, and the form for any other.
func notASCII(text string, form error) error {
	if strings.ContainsFunc(text, func(r rune) bool { return r > unicode.MaxASCII }) {
		return errNotASCII
	}
	return form
}
