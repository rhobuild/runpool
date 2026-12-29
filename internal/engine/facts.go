// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

// Processor is one whole processor in the unit of every count of them.
const Processor int64 = 1_000_000_000

// Facts is what an engine says of itself and of its machine.
type Facts struct {
	Name, Version string
	ID            string // of the engine, the same after a restart
	Kernel        string
	Firewall      string // what the engine writes its own rules with
	Architecture  string // in the words of Go
	Folder        string // of the machine, where it keeps the volumes
	Cgroups       int    // their version, 1 or 2
	Processors    int64  // in billionths of one
	Memory        int64
	Rootless      bool
	Remapped      bool   // root of a container is nobody on the machine
	Outlives      bool   // its containers go on while it restarts
	Walls         []Wall // what it can put around a job
	Supported     bool   // false also for a version that nobody can read
	Floor         string // the oldest version that is supported
}

// Self is the container that this program runs in.
type Self struct {
	Container string
	Image     Image
	Returns   bool              // the engine starts it again after the engine itself was killed
	OnMachine bool              // it is on the network of the machine, and not on one of its own
	Folders   map[string]string // those of the machine, by the folder where it sees them
}
