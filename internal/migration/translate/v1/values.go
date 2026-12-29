// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package v1

import (
	"errors"
	"math"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config/scalar"
)

// says gives what a field says, or what 1.x has for one that is not there. A zero is for 1.x as if
// the field were not there.
func says[T comparable](o *old, field string, absent T, read func(string) (T, error)) T {
	v, is := o.given[field]
	if !is {
		return absent
	}
	one, err := read(v.Text())
	if err != nil {
		o.refuse(v, err.Error())
	}
	if err != nil || one == *new(T) {
		return absent
	}
	return one
}

// word reads one of the words that a field may have, of which the first is what it says when it is
// not there.
func (o *old) word(field string, words ...string) string {
	return says(o, field, words[0], func(text string) (string, error) {
		if text != "" && !slices.Contains(words, text) {
			return "", errors.New("it has to be " + strings.Join(words, " or "))
		}
		return text, nil
	})
}

// zeros are those before another digit, which 1.x passes over in a size and in a number of processors.
var zeros = regexp.MustCompile(`^0+([0-9])`)

func processors(text string) (scalar.Processors, error) {
	return scalar.ParseProcessors(zeros.ReplaceAllString(text, "$1"))
}

// whole reads a number as the library of 1.x does: 1_000 is a thousand, 010 is eight, 0x10 is sixteen
// and 1.9 is one.
func whole(text string) (int64, error) {
	plain := strings.ReplaceAll(text, "_", "")
	if n, err := strconv.ParseInt(plain, 0, 64); err == nil {
		return n, nil
	}
	if n, err := strconv.ParseFloat(plain, 64); err == nil && n >= 0 && n < math.MaxInt64 {
		return int64(n), nil
	}
	return scalar.ParseWhole(text) // which says why it is none
}

// yes reads the words that the library of 1.x takes for a yes or a no.
func yes(text string) (bool, error) {
	switch strings.ToLower(text) {
	case "true", "yes", "y", "on":
		return true, nil
	case "false", "no", "n", "off":
		return false, nil
	}
	return scalar.ParseBool(text) // which says why it is neither
}

// span reads a time as Go does, with a fraction and in any order.
func span(text string) (time.Duration, error) {
	if d, err := time.ParseDuration(text); err == nil && d >= 0 {
		return d, nil
	}
	return scalar.ParseDuration(text) // which says why it is none
}

func addresses(text string) (netip.Prefix, error) {
	one, err := netip.ParsePrefix(text)
	if err != nil || !one.Addr().Is4() || one != one.Masked() {
		return netip.Prefix{}, errors.New("it has to be a range of IPv4 from its first address on, as in 10.0.5.0/24")
	}
	return one, nil
}

var nameForm = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)

// name reads what 1.x takes for the name of anything.
func name(text string) (string, error) {
	if text != "" && !nameForm.MatchString(text) {
		return "", errors.New("it has to be small letters from a to z, digits and hyphens, at most 64, with no hyphen at either end")
	}
	return text, nil
}

func file(text string) (string, error) {
	if text != "" && (!path.IsAbs(text) || path.Clean(text) != text) {
		return "", errors.New("it has to be the whole path of a file, with no // and no . or .. in it")
	}
	return text, nil
}

func asWritten(text string) (string, error) { return text, nil }
