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

// valueOr gives what a field says, or what 1.x has for one that is not there. A zero is for 1.x as if
// the field were not there.
func valueOr[T comparable](s *source, field string, fallback T, parse func(string) (T, error)) T {
	v, is := s.values[field]
	if !is {
		return fallback
	}
	value, err := parse(v.Text())
	if err != nil {
		s.addInvalid(v, err.Error())
	}
	if err != nil || value == *new(T) {
		return fallback
	}
	return value
}

// enumValue reads one of the words that a field may have, of which the first is what it says when it is
// not there.
func (s *source) enumValue(field string, words ...string) string {
	return valueOr(s, field, words[0], func(text string) (string, error) {
		if text != "" && !slices.Contains(words, text) {
			return "", errors.New("it has to be " + strings.Join(words, " or "))
		}
		return text, nil
	})
}

// leadingZeros are those before another digit, which 1.x passes over in a size and in a number of processors.
var leadingZeros = regexp.MustCompile(`^0+([0-9])`)

func parseProcessors(text string) (scalar.Processors, error) {
	return scalar.ParseProcessors(leadingZeros.ReplaceAllString(text, "$1"))
}

// parseInteger reads a number as the library of 1.x does: 1_000 is a thousand, 010 is eight, 0x10 is sixteen
// and 1.9 is one.
func parseInteger(text string) (int64, error) {
	plain := strings.ReplaceAll(text, "_", "")
	if n, err := strconv.ParseInt(plain, 0, 64); err == nil {
		return n, nil
	}
	if n, err := strconv.ParseFloat(plain, 64); err == nil && n >= 0 && n < math.MaxInt64 {
		return int64(n), nil
	}
	return scalar.ParseWhole(text) // which says why it is none
}

// parseBool reads the words that the library of 1.x takes for a yes or a no.
func parseBool(text string) (bool, error) {
	switch strings.ToLower(text) {
	case "true", "yes", "y", "on":
		return true, nil
	case "false", "no", "n", "off":
		return false, nil
	}
	return scalar.ParseBool(text) // which says why it is neither
}

// parseDuration reads a time as Go does, with a fraction and in any order.
func parseDuration(text string) (time.Duration, error) {
	if d, err := time.ParseDuration(text); err == nil && d >= 0 {
		return d, nil
	}
	return scalar.ParseDuration(text) // which says why it is none
}

func parseIPv4Range(text string) (netip.Prefix, error) {
	prefix, err := netip.ParsePrefix(text)
	if err != nil || !prefix.Addr().Is4() || prefix != prefix.Masked() {
		return netip.Prefix{}, errors.New("it has to be a range of IPv4 from its first address on, as in 10.0.5.0/24")
	}
	return prefix, nil
}

var namePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)

// parseName reads what 1.x takes for the name of anything.
func parseName(text string) (string, error) {
	if text != "" && !namePattern.MatchString(text) {
		return "", errors.New("it has to be small letters from a to z, digits and hyphens, at most 64, with no hyphen at either end")
	}
	return text, nil
}

func parsePath(text string) (string, error) {
	if text != "" && (!path.IsAbs(text) || path.Clean(text) != text) {
		return "", errors.New("it has to be the whole path of a file, with no // and no . or .. in it")
	}
	return text, nil
}

// parseText takes any text as it was written.
func parseText(text string) (string, error) { return text, nil }
