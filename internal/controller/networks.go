// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

const (
	// rereads is how long after one reading of the networks the next one comes when no news does,
	// since a piece of news may be lost.
	rereads = time.Minute
	// rests is what passes at least between two readings. An engine tells of each network that a
	// build makes and removes, and one reading stands for all that came meanwhile.
	rests = time.Second
	// aging is when a reading says nothing of now any more. The second one after it ends before, so
	// only a loop that stands still comes to it.
	aging = 3 * rereads
)

// networked is what an engine is asked about its networks.
type networked interface {
	Uplink(ctx context.Context, instance string) (engine.Network, error)
	Ranges(ctx context.Context) ([]netip.Prefix, error)
	Changes(ctx context.Context, changed func()) error
}

// networks keeps each job out of the networks that the machine has now, as far as its profile does
// not open them. One loop reads which those are, and says to admission whether they are known. Each
// live gateway is followed beside it, and what the state is to have is written beside both: neither
// the loop nor a gateway waits for the store, whose disk may hang.
type networks struct {
	engine  networked
	machine func(ctx context.Context) (hostnet.Networks, error)
	heard   func(ctx context.Context, changed func()) error // the news of the machine
	maker   capsule.Maker                                   // of the gateways
	clock   func() time.Time                                // by which a gateway knows the later of two policies
	passed  func(failed error)                              // is told that a look ended, whose own sign says how

	denied  []netip.Prefix
	allowed map[string][]netip.Prefix // by the name of a profile in the form of labels.Fold
	open    bool                      // private networks are, to the jobs of every profile

	store     *state.Store
	admission *admission
	log       *slog.Logger
	news      chan struct{} // there is something to read
	left      atomic.Bool   // the engine ended its news, as when it goes away, and no look that began since has found it
	begun     func()        // is told once one has
	words     chan struct{} // there is something to write
	running   sync.WaitGroup

	mu    sync.Mutex
	now   *finding                     // the last one, or nil before the first
	asked time.Time                    // when the last look began that found what now has
	live  map[int64]*outlet            // the gateways of the live runners, by the row of each
	tends func(o *outlet) (end func()) // has somebody tend a gateway while Run goes on

	others []netip.Prefix // of the loop alone: what the last look that could read found

	// These are of who writes alone.
	noted   map[int64]lack // what the rows of the live runners say, where they say anything
	written struct {       // what the store last took
		others []netip.Prefix // the networks
		asked  time.Time      // when the look began whose heartbeat it has
	}
	rowless, refused trouble
}

// newNetworks takes what the configuration says of the networks, and its profiles.
func newNetworks(e networked, maker capsule.Maker, c config.Network, profiles []config.Profile, store *state.Store, a *admission, log *slog.Logger) *networks {
	n := &networks{
		engine:    e,
		maker:     maker,
		clock:     time.Now,
		passed:    func(error) {},
		begun:     func() {},
		denied:    c.DenyCIDRs,
		allowed:   map[string][]netip.Prefix{},
		open:      c.UnsafePrivateNetworks,
		store:     store,
		admission: a,
		log:       log,
		news:      make(chan struct{}, 1),
		words:     make(chan struct{}, 1),
		live:      map[int64]*outlet{},
		noted:     map[int64]lack{},
		tends:     nobody,
	}
	for _, p := range profiles {
		n.allowed[labels.Fold(p.Name)] = p.AllowPrivateCIDRs
	}
	return n
}

// unknown says why the networks of the machine are not known now, or nothing while they are. It is
// called with the lock held.
func (n *networks) unknown() error {
	switch {
	case n.now == nil:
		return errors.New("the networks of the machine have not been read")
	case n.now.err != nil:
		return fmt.Errorf("the networks of the machine are not known: %w", n.now.err)
	case time.Since(n.asked) >= aging:
		return fmt.Errorf("the networks of the machine have not been read for %s", aging)
	}
	return nil
}

// Rules gives what a job of a profile would begin with now, and takes up no gateway. It is an error while
// the networks are not known.
func (n *networks) Rules(profile string) (rules, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.unknown(); err != nil {
		return rules{}, err
	}
	return n.now.of(profile), nil
}

// Reach gives what a runner begins with, which is for the Job of its capsule, and takes up its
// gateway from then on. So the row of the runner is there before, and its capsule is made after: a
// list that changes in between comes to its gateway as to any other, and an equal one does not. It
// is an error while the networks are not known.
func (n *networks) Reach(r runners.Runner) (engine.Network, egress.Reach, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.unknown(); err != nil {
		return engine.Network{}, egress.Reach{}, err
	}
	begins := n.now.of(r.Profile)
	n.follow(&outlet{id: r.ID, name: r.Name, profile: r.Profile, is: held{rules: &begins}, sure: true})
	return begins.uplink, begins.reach, nil
}

// follow takes up a gateway, in the place of the one that its runner had before, if any. It is
// called with the lock held.
func (n *networks) follow(o *outlet) {
	if last := n.live[o.id]; last != nil {
		last.end()
	}
	n.live[o.id] = o
	o.end = n.tends(o)
}

// Run reads the networks at once, each minute and at each piece of news, and has the gateways
// follow, until ctx ends. What it began has ended when it gives back.
func (n *networks) Run(ctx context.Context) {
	n.tended(func(o *outlet) (end func()) {
		life, end := context.WithCancel(ctx)
		n.running.Go(func() { n.tend(life, o) })
		return end
	})
	defer n.running.Wait()
	defer n.tended(nobody) // Reach may still be called, and nobody would wait for what it began.
	n.running.Go(func() { n.hear(ctx, "the machine", n.heard) })
	n.running.Go(func() {
		n.hear(ctx, "its container engine", func(ctx context.Context, changed func()) error {
			defer n.left.Store(true)
			return n.engine.Changes(ctx, changed)
		})
	})
	n.running.Go(func() { n.write(ctx) })
	for {
		next := time.After(rereads)
		if !n.look(ctx) {
			next = time.After(again)
		}
		n.passed(nil)
		select {
		case <-ctx.Done():
			return
		case <-time.After(rests):
		}
		select {
		case <-ctx.Done():
			return
		case <-n.news:
		case <-next:
		}
	}
}

func (n *networks) tended(by func(o *outlet) (end func())) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.tends = by
}

func nobody(*outlet) (end func()) { return func() {} }

// hear hears the news of one who has networks, and begins again each time that it ends. That
// closes nothing, since a reading each minute does without them.
func (n *networks) hear(ctx context.Context, whose string, hear func(ctx context.Context, changed func()) error) {
	told, wait := false, again
	changed := func() { poke(n.news) }
	for {
		began := time.Now()
		err := hear(ctx, changed)
		if ctx.Err() != nil {
			return
		}
		if time.Since(began) >= rereads { // They were heard for a while, so this is another trouble.
			told, wait = false, again
		}
		if !told {
			n.log.Warn("no news come of the networks of "+whose+", which are read each minute", "error", err)
		}
		told = true
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, rereads)
		changed() // What came meanwhile was told to nobody.
	}
}

// poke says that there is something to do, to one who has not done it yet since the last time or
// has nothing to do.
func poke(who chan<- struct{}) {
	select {
	case who <- struct{}{}:
	default:
	}
}

// look reads the networks once, and says whether it could. It waits for nobody but the engine and
// the machine, which have a time to answer.
func (n *networks) look(ctx context.Context) bool {
	left := n.left.Swap(false) // One that goes away from here on is not back yet, whatever this look finds.
	found := n.read(ctx)
	if ctx.Err() != nil {
		return false // The stop cut it, and that says nothing of the networks.
	}
	if found.err != nil {
		if left {
			n.left.Store(true)
		}
		n.admission.No(causeNetworks, found.asked, networksUnread, oneLine(found.err))
		n.put(found)
		return false
	}
	n.put(found)
	n.admission.Yes(causeNetworks, found.asked, aging) // Whoever starts by it finds the list there.
	if left {
		n.begun() // One that was away for a few seconds had closed nothing.
	}
	if came, went := missing(found.others, n.others), missing(n.others, found.others); n.others != nil && len(came)+len(went) > 0 {
		n.log.Info("the networks of the machine changed", "came", few(came), "went", few(went))
	}
	n.others = found.others
	return true
}

// put has a finding take the place of the last one, when it says anything new, and counts for each
// gateway since when it is without the networks.
func (n *networks) put(found *finding) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.asked = found.asked
	for _, o := range n.live {
		o.hears(found)
	}
	if last := n.now; last == nil || !last.same(found) {
		n.now = found
		if last != nil {
			close(last.next)
		}
	}
	poke(n.words)
}

// missing gives the ranges that another list has not.
func missing(all, other []netip.Prefix) (left []netip.Prefix) {
	has := make(map[netip.Prefix]bool, len(other))
	for _, one := range other {
		has[one] = true
	}
	for _, one := range all {
		if !has[one] {
			left = append(left, one)
		}
	}
	return left
}

// few names some ranges for a person. A machine may have a route to each network of the internet.
func few(all []netip.Prefix) string {
	const most = 10
	var names []string
	for _, one := range all[:min(most, len(all))] {
		names = append(names, one.String())
	}
	text := strings.Join(names, " ")
	if len(all) > most {
		text += fmt.Sprintf(" and %d more", len(all)-most)
	}
	return text
}

// oneLine gives an error that a person reads in one line, though several are joined in it.
func oneLine(err error) string { return strings.ReplaceAll(err.Error(), "\n", "; ") }
