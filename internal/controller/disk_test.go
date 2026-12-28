// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config/scalar"
	"github.com/rhobuild/runpool/v2/internal/disk"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

const (
	gib   = 1 << 30
	inDir = "/state" // the folder of the state
)

var errUnread = errors.New("measure /state: input/output error")

// unread is that for a person.
const unread = "in the controller: measure /state: input/output error"

// space is a disk of 100 GiB with so much free, and with inodes enough.
func space(free int64, paths ...string) disk.Space {
	return disk.Space{Paths: paths, FreeBytes: free, TotalBytes: 100 * gib, Inodes: &disk.Inodes{Free: 6_000_000, Total: 6_553_600}}
}

// measure is an answer of the disks.
type measure func(ctx context.Context) ([]disk.Space, error)

func gives(err error, all ...disk.Space) measure {
	return func(context.Context) ([]disk.Space, error) { return all, err }
}

func nothing(ctx context.Context) ([]disk.Space, error) {
	<-ctx.Done()
	return nil, context.Cause(ctx)
}

// looked is a machine whose disks are looked at. Its other causes have said yes.
type looked struct {
	*judged
	loop *disks
	stop func() // the loop, and wait until it has ended

	answer atomic.Pointer[measure]
	looks  atomic.Int64 // how many there were
}

func watch(t *testing.T, reserve scalar.Size, first measure, body func(l *looked)) {
	t.Helper()
	judge(t, func(j *judged) {
		j.Yes(causeNetworks, always)
		j.Yes(causeIsolation, always)
		l := &looked{judged: j}
		l.answer.Store(&first)
		l.loop = newDisks(inDir, reserve, j.store.Store, j.admission, j.log)
		l.loop.measure = func(ctx context.Context) ([]disk.Space, error) {
			l.looks.Add(1)
			return (*l.answer.Load())(ctx)
		}
		ctx, stop := context.WithCancel(j.Context())
		ended := make(chan struct{})
		go func() { l.loop.Run(ctx); close(ended) }()
		l.stop = func() { stop(); <-ended }
		synctest.Wait()
		body(l)
	})
}

// then gives the disks another answer, and waits for the look that has it.
func (l *looked) then(answer measure) {
	l.answer.Store(&answer)
	passes(looks)
}

func TestALowDiskStartsNothing(t *testing.T) {
	t.Parallel()
	few, large := space(90*gib, root), space(19*gib, root, inDir)
	few.Inodes = &disk.Inodes{Free: 99_999, Total: 6_553_600}
	large.TotalBytes = 3<<40 + 1<<39
	const orLater = ", or after 10 minutes over "
	for name, tc := range map[string]struct {
		answer     measure
		code, text string
	}{
		"below": {gives(nil, space(20*gib-1, root), space(90*gib, inDir)), diskLow,
			"the disk of the images (/ in the controller) has 19.99GiB free of 100GiB: no job starts under 20GiB, which is reserve.freeDisk, and jobs start again with 21GiB" + orLater + "20GiB"},
		"both are below": {gives(nil, space(gib/2, root), space(0, inDir)), diskLow,
			orLater + "20GiB; the disk of the volumes and the state (/state in the controller) has 0B free of 100GiB"},
		"one of two paths is": {gives(nil, large), diskLow, "the disk of the images and the volumes and the state (/ and /state in the controller) has 19GiB free of 3.5TiB"},
		"few inodes": {gives(nil, few), diskLow,
			"(/ in the controller) has 99999 inodes free of 6553600: no job starts under 100000, and jobs start again with 105000" + orLater + "100000"},
		"not measured":           {gives(errors.Join(errUnread, errUnread)), diskUnmeasured, unread + "; measure /state: input/output error"},
		"one is not measured":    {gives(errUnread, space(90*gib, root)), diskUnmeasured, unread},
		"and the other is below": {gives(errUnread, space(gib, root)), diskLow, "the disk of the images (/ in the controller) has 1GiB"},
		"no measure ever came":   {nothing, diskUnmeasured, context.DeadlineExceeded.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			watch(t, 20*gib, tc.answer, func(l *looked) {
				passes(looks + hangs)
				l.is("from the start", tc.code)
				if text := l.row().Admission.Message; !strings.Contains(text, tc.text) || l.logged("level=WARN") != 1 {
					l.Errorf("it says %q, and the log %q; want %q", text, l.said.String(), tc.text)
				}
				l.then(gives(nil, space(21*gib, root), space(21*gib, inDir)))
				l.is("with room", "")
				l.then(tc.answer)
				passes(looks + hangs)
				l.is("after it had room", tc.code)
			})
		})
	}
}

// TestOneLookThatFailsSaysNothing, since the next one may have its answer: the machine stays open,
// or closed for the same reason. The store has that it failed.
func TestOneLookThatFailsSaysNothing(t *testing.T) {
	t.Parallel()
	for code, whole := range map[string]measure{"": gives(nil, space(90*gib, root)), diskLow: gives(nil, space(gib, root))} {
		for how, fails := range map[string]measure{"no answer": nothing, "an answer of one disk": gives(errUnread, space(90*gib, inDir))} {
			t.Run(how+" after "+code, func(t *testing.T) {
				watch(t, 20*gib, whole, func(l *looked) {
					l.is("at first", code)
					was := l.row().Admission
					_, turns := l.told()
					for range 20 {
						l.then(fails)
						passes(hangs)
						l.is("after a look that failed", code)
						if l.row().DisksError == "" {
							l.Error("the store does not say that it failed")
						}
						l.answer.Store(&whole)
						passes(looks - hangs)
						l.is("after the next one", code)
					}
					if now := l.row().Admission; now != was {
						l.Errorf("the store has %+v; want %+v", now, was)
					}
					if _, now := l.told(); now != turns {
						l.Errorf("the pool was opened or closed %d times", now-turns)
					}
				})
			})
		}
	}
}

// TestTheSecondLookThatFailsIsTold, also when the first one found another disk low.
func TestTheSecondLookThatFailsIsTold(t *testing.T) {
	t.Parallel()
	watch(t, 20*gib, gives(nil, space(90*gib, root)), func(l *looked) {
		l.then(gives(errUnread, space(gib, root)))
		l.is("a disk that is low beside one that gave no answer", diskLow)
		l.then(gives(errUnread, space(90*gib, root)))
		l.is("one that gave none again", diskUnmeasured)
	})
}

// TestADiskHasItsTimeToAnswer, and one that takes longer has given none.
func TestADiskHasItsTimeToAnswer(t *testing.T) {
	t.Parallel()
	takes := func(d time.Duration) measure {
		return func(ctx context.Context) ([]disk.Space, error) {
			select {
			case <-time.After(d):
				return []disk.Space{space(90*gib, root)}, nil
			case <-ctx.Done():
				return nil, context.Cause(ctx)
			}
		}
	}
	watch(t, 20*gib, takes(9*time.Second), func(l *looked) {
		passes(9 * time.Second)
		l.is("after nine seconds", "")
		passes(looks - 9*time.Second)
		l.then(takes(11 * time.Second))
		passes(10 * time.Second)
		if h := l.row(); h.DisksError == "" {
			l.Errorf("after ten seconds the store has %+v", h)
		}
	})
}

// TestAnOldMeasureStartsNothing: the loop itself stands still, so nobody else says so.
func TestAnOldMeasureStartsNothing(t *testing.T) {
	t.Parallel()
	watch(t, 20*gib, gives(nil, space(90*gib, root)), func(l *looked) {
		let := make(chan struct{})
		still := measure(func(context.Context) ([]disk.Space, error) { <-let; return []disk.Space{space(90*gib, root)}, nil })
		l.answer.Store(&still)
		passes(89 * time.Second)
		l.is("before it is old", "")
		passes(time.Second)
		l.is("once it is old", diskUnmeasured)
		passes(looks)
		next := measure(nothing)
		l.answer.Store(&next)
		close(let) // What comes then is as old as its question, which came a look after the first.
		l.is("by an answer that is old as it comes", diskUnmeasured)
		if _, turns := l.told(); turns != 2 {
			l.Errorf("the pool was told something %d times; want it opened and closed", turns)
		}
		l.then(gives(nil, space(90*gib, root)))
		l.is("after the next look", "")
	})
}

// TestWhatTheDisksSayIsInTheStore, whether or not jobs may start, and a measure that fails leaves
// the last one with its moment.
func TestWhatTheDisksSayIsInTheStore(t *testing.T) {
	t.Parallel()
	watch(t, 20*gib, gives(nil, space(90*gib, root), space(gib, inDir)), func(l *looked) {
		first := time.Now().UTC().Truncate(time.Millisecond)
		all := []state.Disk{{Holds: []string{"images"}, FreeBytes: 90 * gib}, {Holds: []string{"volumes", "state"}, FreeBytes: gib}}
		if h := l.row(); !reflect.DeepEqual(h.Disks, all) || !h.DisksMeasuredAt.Equal(first) || h.DisksError != "" {
			l.Errorf("the store has %+v", h)
		}
		l.then(gives(errUnread, space(80*gib, root)))
		if h := l.row(); !reflect.DeepEqual(h.Disks, all) || !h.DisksMeasuredAt.Equal(first) || h.DisksError != unread {
			l.Errorf("after a measure that failed the store has %+v", h)
		}
		l.then(gives(nil, space(80*gib, root, inDir)))
		all = []state.Disk{{Holds: []string{"images", "volumes", "state"}, FreeBytes: 80 * gib}}
		if h := l.row(); !reflect.DeepEqual(h.Disks, all) || !h.DisksMeasuredAt.Equal(first.Add(2*looks)) || h.DisksError != "" {
			l.Errorf("after a good one the store has %+v", h)
		}
		l.then(gives(errUnread, space(gib, root)))
		if h := l.row(); !reflect.DeepEqual(h.Disks, all) || h.DisksError != unread {
			l.Errorf("with a low disk beside one that failed the store has %+v", h)
		}
	})
}

// TestTheDisksAreLookedAtWhileTheStoreRefuses, which is told once.
func TestTheDisksAreLookedAtWhileTheStoreRefuses(t *testing.T) {
	t.Parallel()
	watch(t, 20*gib, gives(nil, space(90*gib, root)), func(l *looked) {
		before := l.looks.Load()
		mend := l.store.Break(statetest.Everything, statetest.Never())
		passes(time.Hour)
		if n := l.looks.Load() - before; n != 120 {
			l.Errorf("they were looked at %d times in an hour", n)
		}
		if open, _ := l.told(); !open {
			l.Error("the machine is closed, and its disks have room")
		}
		l.then(gives(nil, space(gib, root)))
		if open, _ := l.told(); open {
			l.Error("the machine is open, and waits for the store to say that a disk is low")
		}
		if n := l.logged("the state does not take"); n != 1 {
			l.Errorf("a store that takes nothing is told %d times", n)
		}
		mend()
		passes(looks)
		l.is("once the store is mended", diskLow)
		if h := l.row(); time.Since(h.DisksMeasuredAt) > looks {
			l.Errorf("the last measure of the store is of %s", h.DisksMeasuredAt)
		}
	})
}

// TestAStopDuringALook ends it at once, in a question to a disk or to the store, and says nothing
// of either. The question is the second one with no answer, which would close the machine.
func TestAStopDuringALook(t *testing.T) {
	t.Parallel()
	for name, hang := range map[string]func(l *looked){
		"of the disks": func(l *looked) { l.then(nothing); passes(looks) },
		"in the store": func(l *looked) { l.store.Break(statetest.Writes, statetest.Never()); passes(looks) },
	} {
		t.Run(name, func(t *testing.T) {
			watch(t, 20*gib, gives(nil, space(90*gib, root)), func(l *looked) {
				hang(l)
				began := time.Now()
				l.stop()
				if took := time.Since(began); took != 0 {
					l.Errorf("it stopped after %s", took)
				}
				l.is("after the stop", "")
				if h := l.row(); strings.Contains(h.DisksError, context.Canceled.Error()) || l.logged("the state does not take") != 0 {
					l.Errorf("the store has %+v, and the log %q", h, l.said.String())
				}
			})
		})
	}
}

// TestTheDisksOfThisMachine are measured by the product, with nothing between.
func TestTheDisksOfThisMachine(t *testing.T) {
	t.Parallel()
	judge(t, func(j *judged) {
		folder := j.TempDir()
		d := newDisks(folder, 0, j.store.Store, j.admission, j.log)
		d.measure = disk.New(root, folder).Measure
		if err := d.look(j.Context()); err != nil {
			j.Error(err)
		}
		h := j.row()
		var holds []string
		for _, one := range h.Disks {
			holds = append(holds, one.Holds...)
			if one.FreeBytes <= 0 {
				j.Errorf("the disk of %v has %d bytes free", one.Holds, one.FreeBytes)
			}
		}
		if !slices.Equal(holds, []string{"images", "volumes", "state"}) || h.DisksError != "" {
			j.Errorf("the store has %+v", h)
		}
	})
}
