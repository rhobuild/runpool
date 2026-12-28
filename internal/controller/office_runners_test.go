// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bufio"
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// adds gives a runner its row, in the set of a profile.
func (o *office) adds(name, profile string) (r runners.Runner) {
	o.Helper()
	o.must(o.store.Update(o.Context(), func(tx *state.Tx) error {
		set, err := tx.EnsureScaleSet(state.NewScaleSet{
			Target:      state.Target{Server: "github.com", Scope: address.Repository, GitHubID: 41, URL: "https://github.com/acme/app"},
			RunnerGroup: state.RunnerGroup{GitHubID: 1}, Profile: profile, Architecture: labels.X64})
		if err != nil {
			return err
		}
		row, err := tx.AddRunner(state.NewRunner{Name: name, Purpose: state.ForJob, ScaleSetID: set.ID,
			ImageReference: "java", ImageDigest: "1", Size: state.Resources{NanoCPUs: 1, MemoryBytes: 1}}, state.Resources{NanoCPUs: day.Nanoseconds(), MemoryBytes: 1 << 30})
		r = runnerOf(row)
		return err
	}))
	return r
}

// makes has the capsule of a runner made with what Reach gives, and goes on meanwhile.
func (o *office) makes(r runners.Runner) {
	o.Helper()
	uplink, reach, err := o.networks.Reach(r)
	o.must(err)
	o.works(r, uplink, reach)
}

// works has a runner at its work in a capsule that begins with some rules.
func (o *office) works(r runners.Runner, uplink engine.Network, reach egress.Reach) {
	job := capsule.Job{Instance: o.store.Instance(), Runner: r.Name, Image: o.image, Wall: engine.WallNone, Uplink: uplink, Reach: reach,
		Limits: engine.Limits{Processors: engine.Processor, Memory: 1 << 30, Processes: 4096, Log: 10 << 20, Stop: 20 * time.Second, Parent: "one"}}
	life, store := o.life, o.store
	go func() {
		// It ends with an error when its controller stops, and its job goes on.
		_, err := o.maker.Run(life, job, func(ctx context.Context, _ string) (secret.Text, error) {
			return secret.Hide("credential"), store.Update(ctx, func(tx *state.Tx) error {
				return errors.Join(tx.MarkRunnerProvisioned(r.ID), tx.MarkRunnerRegistered(r.ID, r.ID, time.Now().Add(day)))
			})
		}, capsule.Tell{Busy: func() {}, Trouble: func(error) {}})
		if err != nil && life.Err() == nil {
			o.Errorf("the capsule of %s ended with %v", r.Name, err)
		}
	}()
}

// begins has a runner at its work, as the controller now knows of it.
func (o *office) begins(name, profile string) runners.Runner {
	o.Helper()
	r := o.adds(name, profile)
	o.makes(r)
	o.told()
	if s := o.written(r).State; s != state.RunnerRegistered {
		o.Fatalf("the runner %s is %s", name, s)
	}
	return r
}

// worker is a runner that works until it is told to end.
func worker(ctx context.Context, p enginetest.Process) int {
	if protocol.Say(p.Out, protocol.Word{Word: protocol.Ready, Runner: "2.339.1"}) != nil {
		return 1
	}
	if _, err := bufio.NewReader(p.In).ReadString('\n'); err != nil {
		return protocol.NoRunner
	}
	select {
	case <-p.Stop:
	case <-ctx.Done():
	}
	return 0
}

// written is what the store has of a runner.
func (o *office) written(r runners.Runner) (found state.Runner) {
	o.Helper()
	o.must(o.store.View(o.Context(), func(v *state.View) error {
		all, err := v.Runners()
		i := slices.IndexFunc(all, func(one state.Runner) bool { return one.ID == r.ID })
		if err == nil && i < 0 {
			err = errors.New("the store has no runner " + r.Name)
		}
		if err == nil {
			found = all[i]
		}
		return err
	}))
	return found
}

// part is one thing of a runner on the machine.
func (o *office) part(r runners.Runner, part engine.Part) (found engine.Object, there bool) {
	for _, one := range o.engine.Left() {
		if one.Owner == (engine.Owner{Instance: o.store.Instance(), Part: part, Runner: r.Name}) {
			return one, true
		}
	}
	return found, false
}

// closes judges which networks the gateway of a runner keeps its job out of.
func (o *office) closes(when string, r runners.Runner, want ...netip.Prefix) {
	o.Helper()
	network, _ := o.part(r, engine.PartNetwork)
	guide, there := o.part(r, engine.PartGateway)
	if !there || !guide.State.Running {
		o.Errorf("%s: %s has no gateway that runs", when, r.Name)
	}
	holds := o.gateways.Of(network.Range).Reach
	for _, one := range []netip.Prefix{branch, depot} {
		if closed := slices.Contains(holds.Closed, one) && !slices.Contains(holds.Allowed, one); closed != slices.Contains(want, one) {
			o.Errorf("%s: that %s is closed to %s is %t", when, one, r.Name, closed)
		}
	}
}

// open lets time go on until a job reaches a network no more, and says how long that took.
func (o *office) open(r runners.Runner, one netip.Prefix) (long time.Duration) {
	network, _ := o.part(r, engine.PartNetwork)
	for ; long < time.Hour; long += time.Second {
		holds := o.gateways.Of(network.Range).Reach
		if _, there := o.part(r, engine.PartGateway); !there || slices.Contains(holds.Closed, one) && !slices.Contains(holds.Allowed, one) {
			break
		}
		passes(time.Second)
	}
	return long
}

// ended judges that a runner works on with no gateway.
func (o *office) ended(when string, r runners.Runner, want bool) {
	o.Helper()
	if _, there := o.part(r, engine.PartGateway); there == want {
		o.Errorf("%s: that %s has a gateway is %t", when, r.Name, there)
	}
	if work, _ := o.part(r, engine.PartCapsule); !work.State.Running {
		o.Errorf("%s: %s does not work any more", when, r.Name)
	}
}

// meets has something done with each later policy that comes to the gateway of a runner, before
// it is taken. With nil they are taken at once again.
func (o *office) meets(runner string, meet func(ctx context.Context) (code int)) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.meeting[runner] = meet
}

func (o *office) meet(ctx context.Context, _ enginetest.Process, next gateway.Policy) int {
	runner := ""
	for _, one := range o.engine.Left() {
		if one.Range == next.Job {
			runner = one.Owner.Runner
		}
	}
	o.mu.Lock()
	meet := o.meeting[runner]
	o.came[runner]++
	o.mu.Unlock()
	if meet != nil {
		return meet(ctx)
	}
	return 0
}

// policies are how many came to the gateways of some runners since the last call.
func (o *office) policies(runners ...runners.Runner) (all []int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, r := range runners {
		all = append(all, o.came[r.Name])
		o.came[r.Name] = 0
	}
	return all
}

// takes is a gateway that is slow with a policy, and takes it.
func takes(long time.Duration) func(context.Context) int {
	return func(context.Context) int { <-time.After(long); return 0 }
}

// refuses is a gateway that takes no policy, and says so by a code.
func refuses(code int) func(context.Context) int { return func(context.Context) int { return code } }

// silent is one that never answers.
func silent(ctx context.Context) int { <-ctx.Done(); return 1 }
