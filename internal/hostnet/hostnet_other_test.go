// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !linux

package hostnet

import (
	"errors"
	"testing"
)

func TestAnotherSystemSaysThatItCannotTell(t *testing.T) {
	if got, err := Read(t.Context()); !errors.Is(err, errors.ErrUnsupported) || !got.equal(Networks{}) {
		t.Errorf("it reads %v, %v", got, err)
	}
	if err := Hear(t.Context(), func() { t.Error("it says that it listens") }); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("the news end with %v", err)
	}
}
