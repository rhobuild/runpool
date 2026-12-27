// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !linux && !darwin

package disk

import (
	"errors"
	"testing"
)

// TestASystemThatIsNotMeasuredSaysSo: any number would read as a disk with room.
func TestASystemThatIsNotMeasuredSaysSo(t *testing.T) {
	if got, err := New(t.TempDir()).Measure(t.Context()); len(got) != 0 || !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("it gave %+v, %v", got, err)
	}
}
