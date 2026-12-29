// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import "errors"

// nameOf gives the name that the controller of an instance has on its machine, as Go and the kernel
// write it, whose first sign says that it has no file. It is the same in every version, or two of
// them would each have a name of their own.
func nameOf(instance string) string { return "@runpool-controller-" + instance }

// ErrNotAlone is of an instance whose name another program of this machine has. Two
// controllers have one instance when a state folder was copied. The lock of each folder
// lets its own in, and each would take the containers of the other for ones that nobody
// leads.
var ErrNotAlone = errors.New("another program of this machine has the name of this instance, " +
	"as a controller that works on a copy of this folder has it: stop one of the two. " +
	"`docker ps --filter label=io.runpool.controller=true` lists the controllers, and " +
	"`ss -xlp` on the machine says which program has the name when none of them does")

// errOwnNetwork is of a controller that no other one would see, or of a command in its
// place.
var errOwnNetwork = errors.New("this program is not on the network of its machine, where it finds whether " +
	"another one has its instance, and what a job may not reach: its container needs `network_mode: host`")
