// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package causes_test

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/causes"
)

// code is an error of the type that is looked for, which may be of another one.
type code struct {
	n  int
	of error
}

func (c code) Error() string { return fmt.Sprint(c.n) }
func (c code) Unwrap() error { return c.of }

// TestEachErrorOfATypeIsFound, however deep it is and whatever is around it.
func TestEachErrorOfATypeIsFound(t *testing.T) {
	one, two, three := code{n: 1}, code{n: 2}, code{n: 3}
	for name, tc := range map[string]struct {
		err  error
		want []int
	}{
		"nothing":            {nil, nil},
		"another":            {errors.Join(io.EOF, fmt.Errorf("a file: %w", io.EOF)), nil},
		"alone":              {one, []int{1}},
		"wrapped":            {fmt.Errorf("a file: %w", fmt.Errorf("a disk: %w", one)), []int{1}},
		"joined":             {errors.Join(two, io.EOF, one), []int{2, 1}},
		"wrapped with other": {fmt.Errorf("%w: %w", io.EOF, one), []int{1}},
		"joined in a join":   {errors.Join(one, fmt.Errorf("a file: %w", errors.Join(io.EOF, two)), three), []int{1, 2, 3}},
		"in one of its type": {code{1, errors.Join(two, three)}, []int{1, 2, 3}},
	} {
		var got []int
		for _, c := range causes.All[code](tc.err) {
			got = append(got, c.n)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v; want %v", name, got, tc.want)
		}
	}
}
