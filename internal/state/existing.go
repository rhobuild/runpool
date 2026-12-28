// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"errors"
)

// OpenExisting is of a command that takes the place of the controller, as an uninstall
// does. It has the folder and the instance until the store is closed, so no controller
// starts meanwhile, neither here nor on a copy of the folder. It makes and moves nothing,
// undoes no change that was cut, and asks for no room on a full disk. Whatever refuses it
// is found before SQLite may write, so it leaves the folder as it was, but for the empty
// file of the lock.
//
// A damaged store opens while it says which instance it is of: whoever gives it up needs
// no repair first. It may answer with less than it had and no error, so who acts on what
// is in it asks Intact before.
//
// The program has no other store of the folder open. This one opens the file and closes it
// before SQLite does, and the system then takes every lock on it from the program.
func OpenExisting(ctx context.Context, dir string, on Machine) (*Store, error) {
	if on == nil {
		return nil, errors.New("a command takes the place of a controller on its machine, and none was given")
	}
	return open(ctx, dir, door{mode: writes, locks: true, on: on}, forms())
}
