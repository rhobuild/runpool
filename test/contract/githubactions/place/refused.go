// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package place

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/actions/scaleset"
)

// ErrRefused is of a scale set or a runner that GitHub will not make as it is written.
var ErrRefused = errors.New("GitHub will not make it as it is written")

// Refused marks the error of the one call that makes a thing when it is such a refusal. Any
// other status speaks of who asks, or of the hour. Neither is it one that the thing exists:
// the client repeats a call whose answer was lost, and finds there what it had made.
func Refused(err error) error {
	failure, ok := errors.AsType[*scaleset.RequestResponseError](err)
	if !ok || failure.Response == nil || strings.Contains(err.Error(), "ExistsException") ||
		!slices.Contains([]int{http.StatusBadRequest, http.StatusUnprocessableEntity}, failure.Response.StatusCode) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrRefused, err)
}
