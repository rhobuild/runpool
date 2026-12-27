// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package disk measures how much is free on the disks where jobs write. What is
// too little, and what follows from it, is for whoever asks.
//
// It gives what the file system of a path says. Inside a container the root is a file
// system of its own, over the disk that has the layers of its image, so that disk is
// told twice when a volume on it is asked too. Both tell of the disk only while the
// container and the volume have no limit of size. With one they tell of that limit,
// and many kernels give what is left of it also when the disk has less. Nothing here
// sees the limit, so whoever starts the program must set none.
package disk

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
)

// Space is what one file system has, and what is free of it for a program that is
// not root. When its paths gave different figures, each is the least of them.
type Space struct {
	// Paths are those that were asked and are on it, in their order.
	Paths                 []string
	FreeBytes, TotalBytes int64
	// Inodes is nil when the file system gives no true number of them, as btrfs.
	// Where none is free nobody makes a file, however many bytes are left.
	Inodes *Inodes

	device uint64
}

// Inodes are how many files and folders a file system can have.
type Inodes struct{ Free, Total int64 }

// Meter measures the same paths each time that it is asked. It serves one caller at
// a time.
type Meter struct {
	ask    func(path string) (Space, error)
	places []place
}

// place is a path, and the question about it that nobody has taken the answer of.
type place struct {
	path string
	open chan answer
}

type answer struct {
	space Space
	err   error
}

// New gives a meter of some paths, which has at least one: a measure of nothing
// would read as a machine with no disk that is low.
func New(path string, others ...string) *Meter {
	m := &Meter{ask: ask, places: []place{{path: path}}}
	for _, other := range others {
		m.places = append(m.places, place{path: other})
	}
	return m
}

// Measure asks for every path at once and waits for the answers until ctx ends. Its
// error names each path that gave none, and what is known of the others is given
// beside it.
func (m *Meter) Measure(ctx context.Context) ([]Space, error) {
	for i := range m.places {
		m.places[i].begin(m.ask)
	}
	var all []Space
	var failed []error
	for i := range m.places {
		p := &m.places[i]
		one, err := p.wait(ctx)
		if err != nil {
			failed = append(failed, &fs.PathError{Op: "measure", Path: p.path, Err: err})
			continue
		}
		one.Paths = []string{p.path}
		all = add(all, one)
	}
	return all, errors.Join(failed...)
}

// begin asks for the path. Nothing ends a question to a disk that hangs, as one on a
// network that is gone, so while it is open there is no other: each would keep a
// thread of this program.
func (p *place) begin(ask func(path string) (Space, error)) {
	if p.open != nil {
		select {
		case <-p.open: // It came after its measure had ended, and is as old as that.
		default:
			return
		}
	}
	open := make(chan answer, 1)
	p.open = open
	go func() {
		space, err := ask(p.path)
		open <- answer{space, err}
	}()
}

func (p *place) wait(ctx context.Context) (Space, error) {
	var got answer
	select {
	case got = <-p.open:
	case <-ctx.Done():
		// The time may have gone by at another path, while this one had answered.
		select {
		case got = <-p.open:
		default:
			return Space{}, fmt.Errorf("no answer: %w", context.Cause(ctx))
		}
	}
	p.open = nil
	return got.space, got.err
}

// add joins a space with that of the same device, or puts it after the others. The
// size does not tell one disk from another: on ZFS it changes with what others write,
// and a folder with a quota has one of its own. The least of each figure counts, since
// a job may have written between two answers, and a quota may have more left than its
// disk.
func add(all []Space, one Space) []Space {
	at := slices.IndexFunc(all, func(s Space) bool { return s.device == one.device })
	if at < 0 {
		return append(all, one)
	}
	same := &all[at]
	same.Paths = append(same.Paths, one.Paths...)
	same.FreeBytes = min(same.FreeBytes, one.FreeBytes)
	same.TotalBytes = min(same.TotalBytes, one.TotalBytes)
	same.Inodes = least(same.Inodes, one.Inodes)
	return all
}

func least(a, b *Inodes) *Inodes {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	return &Inodes{Free: min(a.Free, b.Free), Total: min(a.Total, b.Total)}
}
