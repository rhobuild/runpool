// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
)

// write has the state say what the networks found, until ctx ends. It alone asks the store: a disk
// that hangs holds a change for as long as it hangs, whatever its context, and nothing that keeps a
// job out of a network may wait for that.
func (n *networks) write(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-n.words:
		}
		wait := rests
		taken := n.take(ctx)
		if !n.record(ctx, taken) || !taken {
			wait = again
			poke(n.words)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// restarted takes up the gateway of a runner that another controller began. Nobody knows what it
// goes by. Its time began when its row says. A row that says nothing was true at the last heartbeat,
// and the state may have taken no word after that. One that says that its gateway is gone has nobody
// to tend it.
func restarted(r state.Runner, heartbeat time.Time) *outlet {
	since := r.GatewayErrorSince
	if since.IsZero() {
		since = heartbeat
	}
	if since.Before(r.CreatedAt) {
		since = r.CreatedAt
	}
	now := time.Now()
	since = now.Add(-max(0, now.Sub(since))) // The clock may have been set back.
	return &outlet{
		id: r.ID, name: r.Name, profile: r.Profile, taken: now, is: held{since: since}, sure: true, made: true,
		gone: strings.HasPrefix(r.GatewayError, alone), why: r.GatewayError, reason: r.GatewayError,
	}
}

// take asks the store which runners live, and has somebody tend the gateway of each that an earlier
// controller began. It says whether the store answered. While it does not, those that are known go on.
func (n *networks) take(ctx context.Context) bool {
	n.mu.Lock()
	over := maps.Clone(n.live) // A runner that comes after this moment may be in no answer.
	n.mu.Unlock()
	var rows []state.Runner
	var heartbeat time.Time
	err := n.store.View(ctx, func(v *state.View) error {
		loops, noLoops := v.Loops()
		for _, one := range loops {
			if one.Name == state.LoopNetwork {
				heartbeat = one.LastHeartbeatAt
			}
		}
		var noRows error
		rows, noRows = v.Runners()
		return errors.Join(noLoops, noRows)
	})
	if ctx.Err() != nil {
		return false
	}
	n.rowless.say(n.log, "the state does not say which runners live, so the gateways of an earlier controller may not follow the networks", err)
	if err != nil {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, r := range rows {
		switch known := n.live[r.ID]; {
		case r.State == state.RunnerCreating || r.State == state.RunnerProvisioned:
			// One that is not known is still to call Reach, or its controller ended before it could
			// take a job, and it is only taken away.
		case r.State != state.RunnerRegistered:
			continue
		case known == nil:
			n.follow(restarted(r, heartbeat))
			n.noted[r.ID] = lack{r.GatewayError, r.GatewayErrorSince}
		default:
			known.made = true
		}
		delete(over, r.ID)
	}
	for id := range over {
		n.live[id].end()
		delete(n.live, id)
		delete(n.noted, id)
	}
	return true
}

// lack is what the row of a runner says of its gateway: why it is without the networks of the
// machine, and since when, or nothing.
type lack struct {
	why   string
	since time.Time
}

// lack gives it. Of a gateway that is only being told it says nothing, unless all is to be said.
func (o *outlet) lack(all bool) lack {
	switch {
	case o.is.since.IsZero():
		return lack{}
	case o.why != "":
		return lack{o.why, o.is.since}
	case all && o.made:
		return lack{"it has not taken the networks of the machine yet", o.is.since}
	}
	return lack{}
}

// record writes what is wrong with each gateway, where the row of its runner does not say it yet.
//
// Once the rows could be read it also keeps the heartbeat of the reading, from which the next
// controller counts for a gateway whose row says nothing, and the networks of the machine while each
// live gateway goes by them. Both are due when the networks are others, and else at the first reading
// a minute after the last ones, not with each piece of news. All is one change and of one moment, since
// a disk may hang between two, and a heartbeat that is later than the words would hide what came
// meanwhile.
func (n *networks) record(ctx context.Context, taken bool) bool {
	failed, notes := "", map[int64]lack{}
	n.mu.Lock()
	now, asked := n.now, n.asked
	if err := n.unknown(); err != nil {
		failed = oneLine(err)
	}
	follow, due := failed == "", taken && asked.Sub(n.written.asked) >= rereads-rests
	for id, o := range n.live {
		follow = follow && o.follows()
		has := n.noted[id]
		if is := o.lack(due || has.why != ""); is.why != has.why || !is.since.Equal(has.since) {
			notes[id] = is
		}
	}
	n.mu.Unlock()
	due = due || taken && follow && !slices.Equal(now.others, n.written.others)
	if !due && len(notes) == 0 {
		return true
	}
	err := n.store.Update(ctx, func(tx *state.Tx) error {
		for id, is := range notes {
			if err := is.write(tx, id); err != nil {
				return err
			}
		}
		if !due {
			return nil
		}
		if follow {
			if err := tx.RecordHostCIDRs(now.others); err != nil {
				return err
			}
		}
		return tx.RecordHeartbeat(state.LoopNetwork, failed)
	})
	if ctx.Err() != nil {
		return false
	}
	n.refused.tell(n.log, "what is so of the networks and of the gateways", err)
	if err != nil {
		return false
	}
	maps.Copy(n.noted, notes)
	if due {
		n.written.asked = asked
	}
	if due && follow {
		n.written.others = now.others
	}
	return true
}

func (l lack) write(tx *state.Tx, id int64) (err error) {
	if l.why == "" {
		err = tx.ClearGatewayError(id)
	} else {
		err = tx.SetGatewayError(id, l.why, l.since)
	}
	if errors.Is(err, state.ErrWrongState) || errors.Is(err, state.ErrNotFound) {
		return nil // That runner is over, and is let go when the rows are next read.
	}
	return err
}
