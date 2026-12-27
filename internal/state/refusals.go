// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import "errors"

// A call that gives one of these has written nothing, so its change may go on.
var (
	// ErrNotFound is of a call about what the store does not have.
	ErrNotFound = errors.New("the store does not have it")
	// ErrWrongState is of a step that does not begin where the thing stands.
	ErrWrongState = errors.New("it is not in a state for this")
	// ErrNoRoom is of a runner whose size does not fit beside those that are not
	// removed.
	ErrNoRoom = errors.New("the machine has no room for it")
)
