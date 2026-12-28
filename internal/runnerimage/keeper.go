// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

const (
	// each is how long after one pass over the images the next one comes, and the most that one
	// lasts. After one that failed on this machine it comes soon.
	each, soon = time.Minute, 5 * time.Second
	// changes is how many a pass makes of one reference at most. What is left waits for the next one.
	changes = 10
)

// Keeper has the images of one machine as its configuration asks. Its loop alone changes the
// book, and what may take long goes on beside it.
type Keeper struct {
	Parts
	references map[string]string // of each profile
	woken      chan struct{}
	done       chan func() // what the loop has to keep of each work that ended beside it
	begin      begin       // while Run goes on

	mu      sync.Mutex
	serving map[string]Image     // of each reference that has one here to begin in
	missing map[string]ErrorInfo // of each other one, once something is known of it
	refused map[string]ErrorInfo // of each profile that the image of its reference does not serve

	// These are of the loop alone.
	followed []*followed
	turn     int               // which of them the next pass begins with
	leaving  map[ID]*departure // to have the machine without it
	paused   map[string]pause  // of a registry that wants to be left alone
	next     time.Time         // when the next pass comes
	low      bool              // the disks have no room for another image
	told     told              // what failed on this machine
}

// New prepares to keep the images. Nothing is asked for until Run.
func New(p Parts) *Keeper {
	k := &Keeper{
		Parts: p, woken: make(chan struct{}, 1), done: make(chan func()),
		serving: map[string]Image{}, missing: map[string]ErrorInfo{}, refused: map[string]ErrorInfo{},
		leaving: map[ID]*departure{}, paused: map[string]pause{},
	}
	k.followed, k.references = p.follow()
	return k
}

// Of gives the image in which the next runner of a profile begins: the one in force, or the one
// before it while the machine does not have that. There is none until one passed its check on
// this machine, nor for a profile that it does not serve.
func (k *Keeper) Of(profile string) (Image, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, refused := k.refused[profile]; refused {
		return Image{}, false
	}
	image, is := k.serving[k.references[profile]]
	return image, is
}

// Missing says why a profile has no image, when it has none. It is empty while one is pulled or
// checked and nothing failed yet.
func (k *Keeper) Missing(profile string) ErrorInfo {
	k.mu.Lock()
	defer k.mu.Unlock()
	return cmp.Or(k.refused[profile], k.missing[k.references[profile]])
}

// Find gives an image as the machine has it, for a runner that is about to be made from it.
// It pulls nothing. When somebody removed the image, that is engine.ErrNotFound, which is no
// fault of the image, and the keeper has it here again.
func (k *Keeper) Find(ctx context.Context, of Image) (engine.Image, error) {
	found, err := k.look(ctx, ID{of.Reference, of.Digest})
	if errors.Is(err, engine.ErrNotFound) {
		k.mu.Lock()
		defer k.mu.Unlock()
		if k.serving[of.Reference].Digest == of.Digest {
			delete(k.serving, of.Reference)
		}
		k.wake()
	}
	return found, err
}

func (k *Keeper) wake() {
	select {
	case k.woken <- struct{}{}:
	default: // it is awake already
	}
}

// Run keeps the images until the context ends, and returns once all that it began has ended.
// The book is of the engine that answers now, which whoever calls it has recorded there first: an
// image that passed with another one would serve.
func (k *Keeper) Run(ctx context.Context) {
	ctx, end := context.WithCancel(ctx)
	var beside sync.WaitGroup
	defer beside.Wait()
	defer end()
	k.begin = k.beginning(ctx, &beside)
	for ctx.Err() == nil {
		k.pass(ctx)
		select {
		case <-ctx.Done():
		case <-k.woken:
		case keep := <-k.done:
			keep()
		case <-time.After(time.Until(k.next)):
		}
	}
}

// pass brings each reference one or more steps further, as far as nothing has to be waited for.
func (k *Keeper) pass(ctx context.Context) {
	k.next = time.Now().Add(each)
	if k.low = !k.May(); k.low {
		k.endPulls()
	}
	whole, cancel := within(ctx, each)
	defer cancel()
	err := k.settle(whole)
	if ctx.Err() != nil {
		return // what was cut by the end of the program is no trouble
	}
	if err == nil {
		k.told = nil
	} else {
		k.next = time.Now().Add(soon)
		if k.told.news(err) {
			k.Log.Warn("the images cannot be kept as the configuration asks", "error", err)
		}
	}
	k.Passed(err)
}

// settle goes over what no profile needs, and then over each reference. An engine that does not
// answer says the same of each, so the rest waits for the next pass, which begins with them.
func (k *Keeper) settle(ctx context.Context) error {
	all, err := k.Book.Images(ctx)
	if err != nil {
		err = fmt.Errorf("read the images: %w", err)
		k.blame(err, k.followed...)
		return err
	}
	failed := []error{k.leave(ctx, all)}
	for range k.followed {
		f := k.followed[k.turn]
		k.turn = (k.turn + 1) % len(k.followed)
		err := cmp.Or(k.advance(ctx, f, all), context.Cause(ctx))
		if err == nil {
			continue
		}
		failed = append(failed, fmt.Errorf("the image %s: %w", f.reference, err))
		if errors.Is(err, engine.ErrUnavailable) || ctx.Err() != nil {
			k.blame(err, k.followed...)
			break
		}
		k.blame(err, f)
	}
	return errors.Join(failed...)
}

// advance takes the steps of one reference that wait for nothing.
func (k *Keeper) advance(ctx context.Context, f *followed, all []Row) error {
	seen := sights{}
	for range changes {
		changed, err := k.step(ctx, f, rowsOf(all, f.reference), seen)
		if err != nil || !changed {
			return errors.Join(err, seen.trouble())
		}
		if all, err = k.Book.Images(ctx); err != nil {
			return fmt.Errorf("read the images again: %w", err)
		}
	}
	return seen.trouble()
}

// due says whether a moment has come. When it has not, the loop passes again by then.
func (k *Keeper) due(at time.Time) bool {
	if !time.Now().Before(at) {
		return true
	}
	if at.Before(k.next) {
		k.next = at
	}
	return false
}
