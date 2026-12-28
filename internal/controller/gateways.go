// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
)

const (
	// bears is for how long a gateway may be without the networks of its machine. Then it ends,
	// since nobody knows whether it keeps its job out of all that it has to.
	bears = 10 * time.Minute
	// lastTry is how long a gateway has at least to take a list that it was not given yet, also
	// when that time is over: the list may have come at its last moment, or after a restart.
	lastTry = 30 * time.Second
	// strays is for how long a policy whose answer was lost may still come. Its program ends by
	// itself after gateway.ApplyTime, and an engine that hung may have begun it late.
	strays = 10 * time.Minute
)

// alone begins what the row of a runner says once it has no gateway. None comes after that, so a
// later controller asks for nothing where it finds it.
const alone = "its job goes on with no network: "

// outlet is the gateway of a live runner, the one way out that its job has.
type outlet struct {
	id            int64 // of the row of its runner
	name, profile string
	taken         time.Time // when this controller took it up from an earlier one, or zero

	// The lock of networks guards these.
	end  func() // of who tends it
	is   held
	gets held   // what it goes by if the call that goes on now succeeds
	sure bool   // nothing that was asked of it before can come over what it is held to go by
	made bool   // its runner registered, which comes after its gateway: when that is not there, no other comes
	gone bool   // it does not run any more, and only who tends it says so
	why  string // what its row is to say while it is without the networks

	// These are of who tends it alone.
	tried        *finding      // the last that it did not take
	spent        bool          // it did not take it when its time was over
	other        error         // it takes another form of the policy, for as long as it lives
	reason       string        // why it is without the networks, or was when it was gone
	lost         time.Time     // by the clock, when the last call was made that was lost
	stray        time.Time     // until when the policy of that one may come
	gave, gaveBy time.Time     // when the last call was made that succeeded, and what the clock said
	wait         time.Duration // before the last try
	fails, stays trouble
}

// held is what a gateway is known to go by.
type held struct {
	rules *rules    // nil while either of two policies may be in force, or nobody knows which
	since time.Time // when the first look began whose networks it is not known to go by, or zero
}

// hears counts a finding.
func (h *held) hears(f *finding, profile string) {
	switch {
	case h.rules != nil && f.err == nil && h.rules.equal(f.of(profile)):
		h.since = time.Time{}
	case h.since.IsZero():
		h.since = f.asked
	}
}

// hears counts a finding for both. The lock is held for it, as for follows and left.
func (o *outlet) hears(f *finding) {
	o.is.hears(f, o.profile)
	o.gets.hears(f, o.profile)
}

// follows says whether its job is kept out of all that the last finding closes.
func (o *outlet) follows() bool { return o.gone || o.is.since.IsZero() && o.is.rules != nil && o.sure }

// left is for how long it may still be without the networks. One that another controller began has
// time for one try at least.
func (o *outlet) left() time.Duration {
	if o.is.since.IsZero() {
		return bears
	}
	return max(time.Until(o.is.since.Add(bears)), time.Until(o.taken.Add(lastTry)))
}

// later is how long the next try waits: each time twice as long as the last, up to a limit.
func (o *outlet) later(most time.Duration) time.Duration {
	o.wait = min(max(2*o.wait, time.Second), most)
	return o.wait
}

// tend has one gateway follow each finding while its runner lives. It has no other to look after
// and waits for the engine alone, so what hangs holds no other gateway, nor the end of this one.
func (n *networks) tend(ctx context.Context, o *outlet) {
	for !o.gone {
		news, wait := n.step(ctx, o)
		select {
		case <-ctx.Done():
			return
		case <-news:
		case <-time.After(wait):
		}
	}
}

// step takes a gateway one step nearer to the last finding, and says when the next one comes:
// after some time, or at the news of another finding. After a call that failed there are no news,
// or a flood of lists would be a flood of programs.
func (n *networks) step(ctx context.Context, o *outlet) (news <-chan struct{}, wait time.Duration) {
	n.mu.Lock()
	now, err := n.now, n.unknown()
	if err != nil { // A loop that stands still brings no finding that says it.
		o.is.since = cmp.Or(o.is.since, n.asked)
	}
	may := time.Now().Before(o.stray) // a policy that was lost may still come
	if may && n.clock().Sub(o.gaveBy) < time.Since(o.gave)-time.Second {
		o.sure = false // The clock was set back since the last one, which may be the older one now.
	}
	lacks, sure, left := !o.is.since.IsZero(), o.sure, o.left()
	n.mu.Unlock()
	if err == nil {
		err = o.other
	}
	if err != nil {
		o.reason = oneLine(err)
	} else if o.tried != now && !o.spent {
		left = max(left, lastTry)
	}
	switch {
	case !lacks && sure:
		o.wait, o.stays, o.reason = 0, false, ""
		n.says(o, "")
		if may {
			return now.next, rereads
		}
		return now.next, aging
	case lacks && left <= 0:
		return nil, n.remove(ctx, o)
	case err != nil:
		n.says(o, o.reason)
		return now.next, min(left, rereads)
	}
	return n.give(ctx, o, now, left)
}

// give has a gateway take the rules of a finding, by one call that ends in some time.
func (n *networks) give(ctx context.Context, o *outlet, now *finding, most time.Duration) (news <-chan struct{}, wait time.Duration) {
	want := now.of(o.profile)
	n.mu.Lock()
	made, had := o.made, o.is.rules // before the call, since a gateway may come during it
	o.is.rules, o.gets = nil, held{rules: &want}
	o.gets.hears(n.now, o.profile) // Another one may have come just now.
	n.mu.Unlock()
	limited, enough := context.WithTimeoutCause(ctx, most, errors.New("it did not answer before its time was over"))
	defer enough()
	began, clock := time.Now(), n.clock().Round(0) // The second is by the clock alone, which may be set back.
	renewed, err := n.maker.Renew(limited, n.store.Instance(), o.name, want.uplink, want.reach)
	if ctx.Err() != nil {
		return nil, 0 // The stop or the end of its runner cut it, and that says nothing of it.
	}
	o.fails.say(n.log.With("runner", o.name), "the gateway of a job does not take the networks of the machine", err)
	why := ""
	n.mu.Lock()
	switch {
	case err != nil:
		if errors.Is(err, capsule.ErrOtherForm) {
			o.other = err
		}
		if clock.After(o.lost) {
			o.lost = clock
		}
		o.stray = time.Now().Add(strays)
		o.is.since = cmp.Or(o.is.since, began)
		o.tried, o.spent, o.reason = now, o.left() <= 0, oneLine(err)
		why, wait = o.reason, min(max(0, o.left()), o.later(rereads))
	case renewed:
		// The program of a call that was lost may still run. The gateway refuses it as the older
		// one, but not after the clock was set back. Then the rules are given again until the clock
		// has passed that call, or its program is over.
		o.is, o.gave, o.gaveBy = o.gets, began, clock
		o.wait, o.stays, o.reason = 0, false, "" // What comes next is another trouble.
		if o.sure = clock.After(o.lost) || time.Now().After(o.stray); !o.sure {
			news, wait = now.next, rereads
		}
	case made:
		o.gone, o.is.since = true, cmp.Or(o.is.since, began)
		why = alone + cmp.Or(o.reason, "its gateway ended")
	default: // It is still to come, with what Reach gave, and until this call it let nothing pass.
		o.is = held{rules: had, since: began}
		o.is.hears(n.now, o.profile)
		wait = o.later(again)
	}
	n.mu.Unlock()
	n.says(o, why)
	return news, wait
}

// remove takes away a gateway whose time is over, and says when to ask again. Its job goes on, and
// reaches nothing.
func (n *networks) remove(ctx context.Context, o *outlet) (wait time.Duration) {
	n.mu.Lock()
	made := o.made
	o.is.rules = nil // From now on it may be gone, whatever is answered.
	n.mu.Unlock()
	ended, err := n.maker.EndGateway(ctx, n.store.Instance(), o.name)
	if ctx.Err() != nil {
		return 0
	}
	log := n.log.With("runner", o.name)
	o.stays.say(log, "the gateway of a job is not ended, though its time is over", err)
	switch {
	case err != nil:
		n.says(o, o.reason+"; and a try to end it failed: "+oneLine(err))
	case ended:
		log.Warn("the gateway of a job was ended, and the job goes on with no network", "after", bears, "reason", o.reason)
		o.reason = fmt.Sprintf("its gateway was ended after %d minutes: %s", bears/time.Minute, o.reason)
	}
	if err == nil && (ended || made) {
		n.mu.Lock()
		o.gone = true
		n.mu.Unlock()
		n.says(o, alone+o.reason)
		return 0
	}
	return o.later(again) // One that was still being made may come after this.
}

// says has the row of a runner say what is wrong with its gateway, or nothing.
func (n *networks) says(o *outlet, why string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	o.why = why
	poke(n.words)
}
