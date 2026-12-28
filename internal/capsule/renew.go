// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// renewTime is how long the program that gives a gateway another policy has to answer. It
// ends by itself before, and says why.
const renewTime = gateway.ApplyTime + findTime

// ErrOtherForm is of a gateway that takes another form of the policy than this controller
// gives. It does as long as it lives, so to ask again is of no use.
var ErrOtherForm = errors.New("the gateway takes another form of the policy")

// Renew gives the gateway of a runner the policy by which its job lives from then on: a
// reach, for the two networks of that gateway. The job keeps its count and the connections
// that the policy lets through. All that Renew knows is what the engine says, so any
// controller may ask, whoever began the job.
//
// renewed says that the policy is in force. When it is false with no error, the runner has
// no gateway that runs, and nothing passes. One that is being made may still come, with the
// reach that its Job had, so whoever keeps the policies asks again while the runner lives.
//
// After an error either policy may hold, and the next call serves in both cases, since a
// policy comes whole. An engine goes on with what it was asked when nobody waits for it any
// more. Unless the clock was set back, the policy of such a call never comes over that of a
// later one, whoever made it: a gateway takes none that was asked for before the one that it
// has.
func (m Maker) Renew(ctx context.Context, instance, runner string, uplink engine.Network, reach egress.Reach) (renewed bool, err error) {
	asked := time.Now().UnixNano()
	guide, err := m.find(ctx, engine.Owner{Instance: instance, Part: engine.PartGateway, Runner: runner})
	if err != nil {
		return false, fmt.Errorf("the policy of %s: %w", runner, err)
	}
	if !guide.State.Running {
		return false, nil
	}
	if err = m.renew(ctx, guide, asked, uplink, reach); err == nil {
		return true, nil
	}
	var now engine.State
	lost := within(ctx, findTime, silent, func(ctx context.Context) (err error) {
		now, err = m.Engine.State(ctx, guide.ID)
		return err
	})
	if lost == nil && !now.Running || errors.Is(lost, engine.ErrNotFound) {
		return false, nil // It ended meanwhile, and that is why.
	}
	return false, fmt.Errorf("the policy of %s: %w", runner, err)
}

// EndGateway takes away the gateway of a runner. Its job goes on and reaches nothing. The
// gateway is not asked to end, since one that does not hear would have the time of its job
// for it, and pass on meanwhile what is to be closed. After an error it is asked again, until
// it gives none.
//
// ended says that this call took one away. When it is false with no error, there was none.
func (m Maker) EndGateway(ctx context.Context, instance, runner string) (ended bool, err error) {
	guide, err := m.find(ctx, engine.Owner{Instance: instance, Part: engine.PartGateway, Runner: runner})
	if err == nil && guide.ID != "" {
		err = within(ctx, findTime, silent, func(ctx context.Context) error { return m.Engine.Remove(ctx, guide) })
	}
	if err != nil {
		return false, fmt.Errorf("the gateway of %s: %w", runner, err)
	}
	return guide.ID != "", nil
}

// find gives the one thing of an owner, or one with no ID when he has none. It asks for
// nothing else, so what is wrong with another runner keeps no gateway from its policy.
func (m Maker) find(ctx context.Context, owner engine.Owner) (found engine.Object, err error) {
	err = within(ctx, findTime, silent, func(ctx context.Context) error {
		all, err := m.Engine.Owned(ctx, owner)
		for _, one := range all {
			if one.Owner == owner { // A field that is empty asks for all.
				found, err = one, nil
			}
		}
		return err
	})
	return found, err
}

// renew brings a gateway to a policy, by the program that its image has for it.
func (m Maker) renew(ctx context.Context, guide engine.Object, asked int64, uplink engine.Network, reach egress.Reach) error {
	owner := guide.Owner
	owner.Part = engine.PartNetwork
	network, err := m.find(ctx, owner)
	if err != nil {
		return err
	}
	if !network.Range.IsValid() {
		return errors.New("the network of the job has no range of its own, so none can be made")
	}
	line, err := policyOf(asked, network.Range, uplink, reach)
	if err != nil {
		return err
	}
	if err := m.takes(ctx, guide.ID); err != nil {
		return err
	}
	var code int
	var said []byte
	var dropped int64
	// By its input, since a policy may be longer than an argument.
	err = within(ctx, renewTime, "its program did not answer", func(ctx context.Context) (err error) {
		code, said, dropped, err = m.Engine.Run(ctx, guide.ID, []string{"/" + helperFile, "policy"}, append(line, '\n'), protocol.MaxLine)
		return err
	})
	if err != nil || code == 0 {
		return err
	}
	// No job is in a gateway, so what is said there is Runpool's own.
	why := strings.ToValidUTF8(strings.TrimSpace(string(said)), "\uFFFD")
	if dropped > 0 {
		why += " (cut)"
	}
	if err = fmt.Errorf("its program ended with %d: %s", code, why); code == protocol.OtherForm {
		err = fmt.Errorf("%w: %w", ErrOtherForm, err)
	}
	return err
}

// takes waits until a gateway has said that it is ready, and holds it to the form that it
// said. Until then it writes its first rules, and one that finds others there ends.
func (m Maker) takes(ctx context.Context, id string) error {
	var said protocol.Word
	err := within(ctx, findTime, "no word that the gateway is ready came", func(ctx context.Context) error {
		ctx, enough := context.WithCancel(ctx)
		defer enough()
		_, err := m.Engine.Output(ctx, id, time.Time{}, heard, func(line []byte) {
			if w, err := protocol.Hear(line); err == nil && w.Word == protocol.Ready {
				said = w
				enough()
			}
		})
		return err
	})
	if said.Word == "" {
		if err == nil {
			err = errors.New("the gateway ended and never said that it is ready")
		}
		return err
	}
	if said.Policy != gateway.PolicyVersion {
		return fmt.Errorf("%w: %d, and this controller gives %d", ErrOtherForm, said.Policy, gateway.PolicyVersion)
	}
	return nil
}

// policyOf writes the policy of a job on its network, as its gateway takes it.
func policyOf(asked int64, network netip.Prefix, uplink engine.Network, reach egress.Reach) ([]byte, error) {
	return gateway.Policy{Version: gateway.PolicyVersion, Asked: asked, Job: network, Uplink: uplink.Range, Reach: reach}.Encode()
}

// silent is what is said of an engine that does not answer in its time.
const silent = "the engine did not answer"

// within asks for something that has a limit of time, and says what did not come when that
// is over. An engine says only that the time was over.
func within(ctx context.Context, long time.Duration, late string, ask func(ctx context.Context) error) error {
	ctx, leave := context.WithTimeoutCause(ctx, long, fmt.Errorf("%s in %s", late, long))
	defer leave()
	err := ask(ctx)
	if err != nil && ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}
