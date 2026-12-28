// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"

	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

func (e *Engine) Ranges(ctx context.Context) ([]netip.Prefix, error) {
	listed, err := e.cli.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list the networks: %w", ofDocker(ctx, err))
	}
	var all []netip.Prefix
	for _, one := range listed.Items {
		all = append(all, rangesOf(one.Network)...)
	}
	return all, nil
}

// rangesOf gives the IPv4 ranges of a network. One whose addresses come from
// outside Docker is told with the range of every address, which says nothing of
// where it is.
func rangesOf(one network.Network) (all []netip.Prefix) {
	for _, config := range one.IPAM.Config {
		if config.Subnet.Addr().Is4() && config.Subnet.Bits() > 0 {
			all = append(all, config.Subnet.Masked())
		}
	}
	return all
}

// rangeOf gives the range of a network that has one alone, as each that Runpool makes. One
// that Docker is taking away may still be listed, with none left.
func rangeOf(one network.Network) (alone netip.Prefix) {
	if all := rangesOf(one); len(all) == 1 {
		alone = all[0]
	}
	return alone
}

// Changes tells of each network that comes or goes, also of a swarm, where one
// that goes has another word. Docker ends the news in good order when it stops, and
// that is no end for whoever listens.
func (e *Engine) Changes(ctx context.Context, changed func()) error {
	news := e.cli.Events(ctx, client.EventsListOptions{Filters: make(client.Filters).
		Add("type", string(events.NetworkEventType)).
		Add("event", string(events.ActionCreate), string(events.ActionDestroy), string(events.ActionRemove))})
	for {
		select {
		case <-news.Messages:
			changed()
		case err := <-news.Err:
			if errors.Is(err, io.EOF) {
				err = fmt.Errorf("%w: it ended its news", engine.ErrUnavailable)
			}
			return fmt.Errorf("hear of the networks that change: %w", ofDocker(ctx, err))
		}
	}
}
