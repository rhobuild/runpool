// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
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
	woken chan struct{}
	done  chan func() // what the loop has to keep of each work that ended beside it
	begin begin       // while Run goes on

	mu      sync.Mutex
	serving map[string]offered   // of each profile whose jobs work in an image that is in force, or may
	missing map[string]ErrorInfo // of each one that has none to begin in, once something is known of it
	mended  time.Time            // when this machine last got well of something
	begun   time.Time            // when its engine last began again

	// These are of the loop alone.
	followed []*followed
	turn     int               // which of them the next pass begins with
	leaving  map[ID]*departure // to have the machine without it
	paused   map[string]pause  // of a registry that wants to be left alone
	next     time.Time         // when the next pass comes
	free     int64             // on the disk of the images, or nothing while it has no room for another one
	told     told              // what failed on this machine
}

// offered is an image in force, as one profile has it.
type offered struct {
	Image
	passed bool // as that profile, since this program began
}

// New prepares to keep the images. Nothing is asked for until Run.
func New(p Parts) *Keeper {
	k := &Keeper{
		Parts: p, woken: make(chan struct{}, 1), done: make(chan func()),
		serving: map[string]offered{}, missing: map[string]ErrorInfo{},
		leaving: map[ID]*departure{}, paused: map[string]pause{},
	}
	k.followed = p.follow()
	return k
}

// Of gives the image in which the next runner of a profile begins: the one in force, or the one
// before it while the machine does not have that or it was not checked as this profile. There is
// none until one passed as the profile since this program began, nor for a profile whose jobs do not
// work in the one in force.
func (k *Keeper) Of(profile string) (Image, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if one := k.serving[profile]; one.passed {
		return one.Image, true
	}
	return Image{}, false
}

// Expected is Of, and also gives the image in force while nobody knows whether the jobs of the profile
// work in it: its check goes on, or failed on this machine. What a machine does with its jobs can be
// checked meanwhile.
func (k *Keeper) Expected(profile string) (Image, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	one, is := k.serving[profile]
	return one.Image, is
}

// Recall has Expected and Find answer by the rows of a book and by what the machine has, as Run does when it
// begins. It pulls, checks and writes nothing: it is for whoever judges a machine on which no Keeper runs.
func (k *Keeper) Recall(ctx context.Context, all []Row) error {
	for _, f := range k.followed {
		has, seen := rowsOf(all, f.reference), sights{}
		for _, r := range []*Row{has.current, has.previous} {
			if r == nil {
				continue
			}
			if err := k.see(ctx, r.ID, seen); err != nil {
				return fmt.Errorf("look for %s: %w", r.name(), err)
			}
		}
		k.publish(f, has, seen)
	}
	return nil
}

// Missing says why a profile has no image, when it has none. It is empty while one is pulled or
// checked and nothing failed yet.
func (k *Keeper) Missing(profile string) ErrorInfo {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.missing[profile]
}

// Find gives an image as the machine has it, for a runner that is about to be made from it.
// It pulls nothing. When somebody removed the image, that is engine.ErrNotFound, which is no
// fault of the image, and the keeper has it here again.
func (k *Keeper) Find(ctx context.Context, of Image) (engine.Image, error) {
	found, err := k.look(ctx, ID{of.Reference, of.Digest})
	if errors.Is(err, engine.ErrNotFound) {
		k.mu.Lock()
		defer k.mu.Unlock()
		maps.DeleteFunc(k.serving, func(_ string, one offered) bool { return one.Reference == of.Reference && one.Digest == of.Digest })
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

// Mended says that this machine got well of something that may keep images from being pulled or
// checked: its engine answers again, or what kept its jobs away is over. What failed for that is tried
// again without the rest of its wait. It waits for nobody.
func (k *Keeper) Mended() {
	k.mu.Lock()
	k.mended = time.Now()
	k.mu.Unlock()
	k.wake()
}

// Begun says that the engine began again, which mends the machine. Its proxy and its servers of names
// may be others now, so what a registry did not give is asked for again too.
func (k *Keeper) Begun() {
	k.mu.Lock()
	k.begun = time.Now()
	k.mu.Unlock()
	k.Mended()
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
	if k.free = k.Free(); k.free == 0 {
		k.endPulls()
	}
	whole, cancel := within(ctx, each)
	defer cancel()
	said, unsaid := k.settle(whole)
	if ctx.Err() != nil {
		return // what was cut by the end of the program is no trouble
	}
	err := errors.Join(said, unsaid)
	if err == nil {
		k.told = nil
	} else {
		k.next = time.Now().Add(soon)
		if k.told.news(err) {
			k.Log.Warn("the images cannot be kept as the configuration asks", "error", err)
		}
	}
	k.Passed(errors.Join(unsaid, k.unwritten()))
}

// unwritten says why some references have no row yet, when something is in their way: their registries
// say of no digest that the tag has it. A registry that fails another reference is in the row of that one.
func (k *Keeper) unwritten() (all error) {
	told := map[string]bool{}
	for _, f := range k.followed {
		told[f.registry] = told[f.registry] || f.written && f.ask.wrong.Code == RegistryFailing
	}
	for _, f := range k.followed {
		if why := f.ask.wrong; !f.written && why.Code != "" && !told[f.registry] {
			all = errors.Join(all, errors.New(why.Message))
		}
	}
	return all
}

// settle goes over what no profile needs, and then over each reference. An engine that does not
// answer says the same of each, so the rest waits for the next pass, which begins with them. What the
// rows say of it is apart.
func (k *Keeper) settle(ctx context.Context) (said, unsaid error) {
	all, err := k.Book.Images(ctx)
	if err != nil {
		err = fmt.Errorf("read the images: %w", err)
		k.blame(err, k.followed...)
		return nil, err
	}
	failed := []error{k.leave(ctx, all)}
	for range k.followed {
		f := k.followed[k.turn]
		k.turn = (k.turn + 1) % len(k.followed)
		shown, err := k.advance(ctx, f, all)
		if shown != nil {
			said = errors.Join(said, fmt.Errorf("the image %s: %w", f.reference, shown))
			k.blame(shown, f)
		}
		if err = cmp.Or(err, context.Cause(ctx)); err == nil {
			continue
		}
		failed = append(failed, fmt.Errorf("the image %s: %w", f.reference, err))
		if errors.Is(err, engine.ErrUnavailable) || ctx.Err() != nil {
			k.blame(err, k.followed...)
			break
		}
		k.blame(err, f)
	}
	return said, errors.Join(failed...)
}

// advance takes the steps of one reference that wait for nothing.
func (k *Keeper) advance(ctx context.Context, f *followed, all []Row) (said, unsaid error) {
	seen := sights{}
	for range changes {
		has := rowsOf(all, f.reference)
		changed, err := k.step(ctx, f, has, seen)
		if err != nil {
			said, unsaid = seen.trouble(rows{}) // no row may have it yet
			return said, errors.Join(err, unsaid)
		}
		if !changed {
			return seen.trouble(has)
		}
		if all, err = k.Book.Images(ctx); err != nil {
			return nil, fmt.Errorf("read the images again: %w", err)
		}
	}
	return seen.trouble(rows{})
}

// ready says whether it is time to try something again.
func (k *Keeper) ready(t *try) bool {
	k.mu.Lock()
	mended, begun := k.mended, k.begun
	k.mu.Unlock()
	return k.due(t.next(mended, begun))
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
