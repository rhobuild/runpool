// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config/scalar"
	"github.com/rhobuild/runpool/v2/internal/disk"
	"github.com/rhobuild/runpool/v2/internal/state"
)

const (
	// looks is how long after one look at the disks the next one comes. A look costs two questions
	// to the system and one write. A job fills a disk in minutes, and what a look finds stops no
	// job that runs, only the next one.
	looks = 30 * time.Second
	// hangs is after how long a disk that gives no answer is taken for one that will give none.
	hangs = 10 * time.Second
	// old is when a measure says nothing of now any more. The second look after it ends before, so
	// only a loop that stands still comes to it.
	old = 3 * looks
	// settles is how long a disk that was low has to keep over its floor if no more than that is free.
	settles = 10 * time.Minute
)

// root is the disk of the images and of what a job writes in its container, as the controller
// sees it from its own.
const root = "/"

// disks looks at the disks where jobs write, and says to admission whether there is room and to
// the store how much.
type disks struct {
	measure   func(ctx context.Context) ([]disk.Space, error) // that of Parts, for its one caller
	holds     map[string][]string                             // what lives on the disk of each path
	reserve   floor                                           // in bytes
	low       map[string]time.Time                            // when what is low was last under its floor, by its name
	blind     bool                                            // the last look failed
	free      atomic.Int64                                    // on the disk of the images, or none when that is low, or was not measured as two looks in a row failed
	passed    func(failed error)                              // is told of each look, with what failed in it
	store     *state.Store
	admission *admission
	log       *slog.Logger
	refused   trouble
}

// newDisks takes the folder of the state, which is a volume of Docker and so on the disk of the
// volumes of the jobs, and how much is to stay free on each disk.
func newDisks(folder string, reserve scalar.Size, store *state.Store, a *admission, log *slog.Logger) *disks {
	stop := int64(reserve)
	return &disks{
		holds:     map[string][]string{root: {"images"}, folder: {"volumes", "state"}},
		reserve:   floor{stop, stop + min(stop/20, 1<<30)},
		low:       map[string]time.Time{},
		passed:    func(error) {},
		store:     store,
		admission: a,
		log:       log,
	}
}

// floor is how much of something has to be free. Under stop no job starts. Then they start again
// once there is start, or once it was not under stop for as long as settles. With stop alone a
// disk that stays about it would open and close the machine at each look, and GitHub takes back
// each job that came in between. With both and no time a disk that never has much more than its
// reserve would keep the machine closed for ever after one bad hour.
type floor struct{ stop, start int64 }

// inodes is the floor of the inodes of a disk that has so many. No file is made without one, and
// a job may take some hundred thousand. A small disk never has as many, so there it is a tenth.
func inodes(total int64) floor {
	stop := min(100_000, total/10)
	return floor{stop, stop + stop/20}
}

// Run looks at the disks until ctx ends.
func (d *disks) Run(ctx context.Context) {
	next := time.NewTicker(looks)
	defer next.Stop()
	for {
		if err := d.look(ctx); ctx.Err() == nil {
			d.passed(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-next.C:
		}
	}
}

// look measures the disks once, and gives what failed in it. What it finds goes to admission before
// the store, which may be on the disk that is full or hangs.
func (d *disks) look(ctx context.Context) error {
	asked := time.Now()
	limited, over := context.WithTimeout(ctx, hangs)
	defer over()
	spaces, unread := d.measure(limited)
	if ctx.Err() != nil {
		return nil // The stop cut it, and that says nothing of the disks.
	}
	failed := ""
	if unread != nil { // It has a line for each path, and a person reads them in one.
		failed = "in the controller: " + oneLine(unread)
	}
	// One disk may be low while another does not answer, and the first is what to tell.
	var low []string
	free, measured := int64(0), false
	for _, s := range spaces {
		short := d.short(s)
		low = append(low, short...)
		if slices.Contains(s.Paths, root) { // An image takes room of no other disk.
			if measured = true; len(short) == 0 {
				free = s.FreeBytes
			}
		}
	}
	if measured || d.blind {
		d.free.Store(free)
	}
	switch {
	case len(low) > 0:
		d.admission.No(causeDisk, asked, diskLow, strings.Join(low, "; "))
	case failed == "":
		d.admission.Yes(causeDisk, asked, old)
	case d.blind:
		d.admission.No(causeDisk, asked, diskUnmeasured, failed)
	default: // One failure alone says nothing: what the look before found is not old yet.
	}
	d.blind = failed != ""
	refused := d.store.Update(ctx, func(tx *state.Tx) error {
		if failed != "" {
			return tx.RecordDisksError(failed)
		}
		return tx.RecordDisks(d.rows(spaces))
	})
	if ctx.Err() == nil {
		d.refused.tell(d.log, "how much is free on the disks", refused)
	}
	return errors.Join(unread, refused)
}

// short says of each thing that is low on a disk how much is free, and when jobs start again.
func (d *disks) short(s disk.Space) (all []string) {
	name := fmt.Sprintf("the disk of the %s (%s in the controller)", strings.Join(d.on(s), " and the "), strings.Join(s.Paths, " and "))
	if f := d.reserve; d.under(name+", bytes", s.FreeBytes, f) {
		all = append(all, fmt.Sprintf("%s has %s free of %s: no job starts under %s, which is reserve.freeDisk, and jobs start again with %s, or after %d minutes over %[4]s",
			name, Size(s.FreeBytes), Size(s.TotalBytes), scalar.Size(f.stop), enough(f.start), settles/time.Minute))
	}
	if s.Inodes == nil {
		return all // It counts none, so nothing but its bytes keeps a file from being made.
	}
	if f := inodes(s.Inodes.Total); d.under(name+", inodes", s.Inodes.Free, f) {
		all = append(all, fmt.Sprintf("%s has %d inodes free of %d: no job starts under %d, and jobs start again with %d, or after %d minutes over %[4]d",
			name, s.Inodes.Free, s.Inodes.Total, f.stop, f.start, settles/time.Minute))
	}
	return all
}

func (d *disks) under(what string, free int64, f floor) bool {
	switch {
	case free < f.stop:
		d.low[what] = time.Now()
	case free >= f.start || time.Since(d.low[what]) >= settles:
		delete(d.low, what)
	}
	_, low := d.low[what]
	return low
}

// Size writes a number of bytes in the largest unit of the configuration that it fills. What is
// after two decimals is cut, so that nothing under a limit is written as the limit.
func Size(bytes int64) string { return decimals(bytes, false) }

// enough writes a limit in that form. What is after two decimals is rounded up, so that a disk
// with as much as it says is not under the limit.
func enough(bytes int64) string { return decimals(bytes, true) }

func decimals(bytes int64, up bool) string {
	unit, name := int64(1), "B"
	for _, next := range []string{"KiB", "MiB", "GiB", "TiB"} {
		if bytes < unit<<10 {
			break
		}
		unit, name = unit<<10, next
	}
	rest := bytes % unit * 100
	if up {
		rest += unit - 1
	}
	hundredths := bytes/unit*100 + rest/unit
	text := fmt.Sprintf("%d.%02d", hundredths/100, hundredths%100)
	return strings.TrimSuffix(strings.TrimRight(text, "0"), ".") + name
}

func (d *disks) rows(spaces []disk.Space) (all []state.Disk) {
	for _, s := range spaces {
		all = append(all, state.Disk{Holds: d.on(s), FreeBytes: s.FreeBytes})
	}
	return all
}

// on gives what lives on a disk.
func (d *disks) on(s disk.Space) (all []string) {
	for _, path := range s.Paths {
		all = append(all, d.holds[path]...)
	}
	return all
}
