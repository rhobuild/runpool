// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"io/fs"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/gateway/gatewaytest"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// Networks that a machine may be on. The first is among the ranges that are always closed, and
// the others are public, so that a job reaches them until the machine names them.
var (
	lan    = netip.MustParsePrefix("192.168.1.0/24")
	branch = netip.MustParsePrefix("9.9.9.0/24")
	depot  = netip.MustParsePrefix("8.8.8.0/24")
	// here is what the machine takes for itself.
	here = []netip.Prefix{netip.MustParsePrefix("192.168.1.7/32")}
)

// office is a machine whose networks a test changes, and the networks of a controller there. The
// engine, the store and the gateways are the shared fakes, and what is between them is the product.
type office struct {
	*judged
	networks *networks
	engine   *enginetest.Engine
	maker    capsule.Maker
	image    engine.Image

	// A test sets these before the controller starts.
	gateways gatewaytest.Gateways
	file     config.Network
	profiles []config.Profile

	life context.Context // of the controller
	stop func()          // ends all of it but its admission, and waits

	news chan struct{} // of the machine, once somebody hears

	mu      sync.Mutex
	has     hostnet.Networks
	reads   []time.Time   // when the machine was asked for its networks
	broken  error         // what the machine says in their place
	silence chan struct{} // until it is closed the machine says nothing at all, when there is one
	deaf    error         // what ends its news
	lingers time.Duration // for how long who hears them goes on after the stop
	ahead   time.Duration // the clock that orders the policies, or behind when it is less than zero

	// These are of the gateways, by the names of their runners.
	meeting map[string]func(ctx context.Context) (code int)
	came    map[string]int // the later policies
}

// open gives a machine on one network to a test, with a controller that has read it.
func open(t *testing.T, change func(o *office), body func(o *office)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		machine := enginetest.Machine()
		machine.Outlives = true
		o := &office{engine: enginetest.New(t, machine), news: make(chan struct{}),
			meeting: map[string]func(context.Context) int{}, came: map[string]int{},
			profiles: []config.Profile{{Name: "plain"}, {Name: "opens", Shared: config.Shared{AllowPrivateCIDRs: []netip.Prefix{branch}}}},
			has:      hostnet.Networks{Own: here, Others: []netip.Prefix{lan}}}
		o.gateways.Meets = o.meet
		o.image = engine.Image{Architecture: machine.Architecture, User: "runner", Folder: "/home/runner"}
		o.image.ID = o.engine.Add(o.image, map[string]enginetest.Program{protocol.HelperPath: worker})
		own := o.engine.Add(engine.Image{Architecture: machine.Architecture}, map[string]enginetest.Program{"/runpool-helper": o.gateways.Program})
		o.maker = capsule.Maker{Engine: o.engine, Image: own, Architecture: machine.Architecture, Files: fstest.MapFS{
			"runpool-helper": {Data: []byte("the helper"), Mode: 0o755}, "runpool-tools": {Mode: fs.ModeDir | 0o755}}}
		if change != nil {
			change(o)
		}
		o.judged = judging(t, statetest.New(t))
		o.must(o.store.Update(t.Context(), func(tx *state.Tx) error {
			return errors.Join(tx.ProposeImage(state.NewImage{Reference: "java", Digest: "1"}),
				tx.RecordImageCheckPassed("java", "1", "2.339.1"), tx.MakeImageCurrent("java", "1"))
		}))
		o.starts()
		body(o)
		o.stop()
		o.end()
	})
}

// starts has a controller read the networks, with nothing else against the machine.
func (o *office) starts() {
	o.Yes(causeDisk, always)
	o.Yes(causeIsolation, always)
	o.networks = newNetworks(o.engine, o.maker, o.file, o.profiles, o.store.Store, o.admission, o.log)
	o.networks.machine, o.networks.heard, o.networks.clock = o.read, o.hear, o.clock
	var running sync.WaitGroup
	life, end := context.WithCancel(o.Context())
	o.life, o.stop = life, func() { end(); running.Wait() }
	running.Go(func() { o.networks.Run(life) })
	synctest.Wait()
}

// restart ends the controller, and has another one start once some time has passed.
func (o *office) restart(after time.Duration) {
	o.stop()
	passes(after)
	o.judged = o.judged.restart()
	o.starts()
}

func (o *office) must(err error) {
	o.Helper()
	if err != nil {
		o.Fatal(err)
	}
}

func (o *office) read(context.Context) (hostnet.Networks, error) {
	o.mu.Lock()
	silence := o.silence
	o.mu.Unlock()
	if silence != nil {
		<-silence
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reads = append(o.reads, time.Now())
	if o.broken != nil {
		return hostnet.Networks{}, o.broken
	}
	return o.has, nil
}

func (o *office) hear(ctx context.Context, changed func()) error {
	changed()
	for {
		o.mu.Lock()
		deaf := o.deaf
		o.mu.Unlock()
		if deaf != nil {
			return deaf
		}
		select {
		case <-ctx.Done():
			<-time.After(o.lingers)
			return nil
		case <-o.news:
			changed()
		}
	}
}

func (o *office) clock() time.Time {
	o.mu.Lock()
	defer o.mu.Unlock()
	return time.Now().Round(0).Add(o.ahead)
}

// sets puts the clock ahead of the time, or behind it.
func (o *office) sets(ahead time.Duration) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ahead = ahead
}

// moves puts the machine on other networks, and tells nobody.
func (o *office) moves(others ...netip.Prefix) {
	o.answers(hostnet.Networks{Own: here, Others: others})
}

// answers has the machine say these.
func (o *office) answers(has hostnet.Networks) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.has = has
}

// breaks has the machine give an error in the place of its networks, or none.
func (o *office) breaks(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.broken = err
}

// stands has whoever reads the machine from now on wait until it goes on, for longer than his limit.
func (o *office) stands() (goesOn func()) {
	o.mu.Lock()
	defer o.mu.Unlock()
	silence := make(chan struct{})
	o.silence = silence
	return func() { close(silence) }
}

// told passes a piece of news on, with all that comes of it.
func (o *office) told() {
	o.Helper()
	select {
	case o.news <- struct{}{}:
	case <-time.After(time.Hour):
		o.Fatal("nobody hears the news of the machine")
	}
	passes(2 * rests)
}

// readings are how many times the machine was asked since the last call.
func (o *office) readings() (n int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	n, o.reads = len(o.reads), nil
	return n
}

// uplink is the network by which the gateways lead out.
func (o *office) uplink() engine.Object {
	left := o.engine.Left()
	return left[slices.IndexFunc(left, func(one engine.Object) bool { return one.Owner.Part == engine.PartUplink })]
}
