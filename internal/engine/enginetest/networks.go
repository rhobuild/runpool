// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"context"
	"fmt"
	"net/netip"
	"slices"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

func (e *Engine) Uplink(ctx context.Context, instance string) (engine.Network, error) {
	return ask(ctx, e, Uplink, func(context.Context) (engine.Network, error) {
		if !engine.OneInstance(instance) {
			return engine.Network{}, fmt.Errorf("an uplink is of one instance, and %q is none", instance)
		}
		owner := engine.Owner{Instance: instance, Part: engine.PartUplink}
		e.mu.Lock()
		defer e.mu.Unlock()
		for _, o := range e.objects {
			switch {
			case o.Kind != engine.KindNetwork || o.Owner != owner:
			case !o.Range.IsValid():
				return engine.Network{}, fmt.Errorf("the uplink %q has no IPv4 range", o.Name)
			default:
				return engine.Network{ID: o.ID, Range: o.Range}, nil
			}
		}
		made, err := e.put(engine.KindNetwork, "runpool-"+instance+"-uplink", owner.Labels())
		if err != nil { // its name is of somebody else
			return engine.Network{}, fmt.Errorf("make the uplink of %s: %w", instance, engine.ErrForeignResource)
		}
		return engine.Network{ID: made.ID, Range: made.Range}, nil
	})
}

// OpenJobNetwork leaves what it had made when it fails in the middle, as one
// that lost its engine would.
func (e *Engine) OpenJobNetwork(ctx context.Context, uplink engine.Network, gateway engine.Container) (engine.JobNetwork, error) {
	return ask(ctx, e, OpenJobNetwork, func(context.Context) (engine.JobNetwork, error) {
		if err := gateway.Check(); err != nil {
			return engine.JobNetwork{}, err // before there is a network
		}
		if gateway.Owner.Part != engine.PartGateway {
			return engine.JobNetwork{}, fmt.Errorf("the container %q is no gateway", gateway.Name)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		out := e.find(engine.KindNetwork, uplink.ID)
		if out == nil {
			return engine.JobNetwork{}, fmt.Errorf("the uplink %s of the gateway %q: %w", engine.ShortID(uplink.ID), gateway.Name, engine.ErrNotFound)
		}
		if out.Owner != (engine.Owner{Instance: gateway.Owner.Instance, Part: engine.PartUplink}) {
			return engine.JobNetwork{}, fmt.Errorf("the network %q is not the uplink of %s: %w", out.Name, gateway.Owner.Instance, engine.ErrForeignResource)
		}
		owner := engine.Owner{Instance: gateway.Owner.Instance, Part: engine.PartNetwork, Runner: gateway.Owner.Runner}
		closed, err := e.put(engine.KindNetwork, gateway.Name, owner.Labels())
		if err != nil {
			return engine.JobNetwork{}, err
		}
		id, err := e.create(gateway, closed.ID, out.ID)
		if err != nil {
			return engine.JobNetwork{}, err
		}
		if err := e.start(e.find(engine.KindContainer, id).container); err != nil {
			return engine.JobNetwork{}, err
		}
		return engine.JobNetwork{
			Network: engine.Network{ID: closed.ID, Range: closed.Range},
			Gateway: id, Address: closed.Range.Addr().Next().Next(),
		}, nil
	})
}

func (e *Engine) Ranges(ctx context.Context) ([]netip.Prefix, error) {
	return ask(ctx, e, Ranges, func(context.Context) ([]netip.Prefix, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.spans(), nil
	})
}

func (e *Engine) spans() (all []netip.Prefix) {
	for _, o := range e.objects {
		if o.Range.IsValid() {
			all = append(all, o.Range)
		}
	}
	return all
}

// span is the first range that no network has.
func (e *Engine) span() netip.Prefix {
	taken := e.spans()
	for number := 0; ; number++ {
		free := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(number >> 8), byte(number), 0}), 24)
		if !slices.Contains(taken, free) {
			return free
		}
	}
}

func (e *Engine) Changes(ctx context.Context, changed func()) error {
	_, err := ask(ctx, e, Changes, func(ctx context.Context) (none, error) {
		e.mu.Lock()
		told := e.changes
		e.mu.Unlock()
		for {
			e.mu.Lock()
			now, news := e.changes, e.news
			e.mu.Unlock()
			for ; told < now; told++ {
				changed()
			}
			select {
			case <-news:
			case <-ctx.Done():
				return none{}, context.Cause(ctx)
			}
		}
	})
	return err
}

func (e *Engine) tell() {
	e.changes++
	close(e.news)
	e.news = make(chan struct{})
}
