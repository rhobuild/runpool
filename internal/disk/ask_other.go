// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !linux && !darwin

package disk

import "errors"

// ask measures nothing here, since every controller is on Linux. It lets the rest be
// built and tested.
func ask(string) (Space, error) { return Space{}, errors.ErrUnsupported }
