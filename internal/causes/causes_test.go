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
	err := errors.Join(code{1, errors.Join(code{n: 2}, io.EOF)}, fmt.Errorf("a file: %w", errors.Join(io.EOF, code{n: 3})))
	var got []int
	for _, one := range causes.All[code](err) {
		got = append(got, one.n)
	}
	if !slices.Equal(got, []int{1, 2, 3}) || causes.All[code](nil) != nil {
		t.Errorf("it finds %v", got)
	}
}
