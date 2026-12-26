// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/api/types/network"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// TestTheRangesAreOfEveryNetwork, whoever made it. The network of the machine has
// none, and one that takes its addresses from elsewhere is told by Docker with the
// range of all: a policy that refuses it would refuse everything.
func TestTheRangesAreOfEveryNetwork(t *testing.T) {
	with := func(all ...string) network.Network {
		return network.Network{IPAM: network.IPAM{Config: subnets(all...)}}
	}
	s := &stock{t: t, networks: []network.Network{
		anUplink("mine"), with(), with("172.17.0.0/16", "172.18.0.9/16"), with("0.0.0.0/0"), {IPAM: network.IPAM{Config: []network.IPAMConfig{{}}}},
	}}
	got, err := engineOf(t, s.answer).Ranges(t.Context())
	want := []netip.Prefix{netip.MustParsePrefix("10.9.0.0/24"), netip.MustParsePrefix("172.17.0.0/16"), netip.MustParsePrefix("172.18.0.0/16")}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
}

// TestTheEndOfTheNewsIsTold. Until then a network that comes or goes is told, and
// nothing else that happens.
func TestTheEndOfTheNewsIsTold(t *testing.T) {
	happens := []events.Message{
		{Type: events.NetworkEventType, Action: events.ActionCreate}, {Type: events.NetworkEventType, Action: events.ActionConnect},
		{Type: events.ContainerEventType, Action: events.ActionCreate}, {Type: events.NetworkEventType, Action: events.ActionDestroy},
		{Type: events.NetworkEventType, Action: events.ActionRemove}, {Type: events.VolumeEventType, Action: events.ActionDestroy},
	}
	const all = 3
	for name, c := range map[string]struct {
		end  func(news *io.PipeWriter, enough func())
		want error
	}{
		"Docker stops in good order": {func(news *io.PipeWriter, _ func()) { news.Close() }, engine.ErrUnavailable},
		"Docker is cut":              {func(news *io.PipeWriter, _ func()) { news.CloseWithError(io.ErrUnexpectedEOF) }, engine.ErrUnavailable},
		"whoever listens has enough": {func(_ *io.PipeWriter, enough func()) { enough() }, context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, enough := context.WithCancel(t.Context())
				defer enough()
				news, w := io.Pipe()
				e := engineOf(t, func(r *http.Request) (int, any, error) {
					context.AfterFunc(r.Context(), func() { w.CloseWithError(r.Context().Err()) })
					by := filters(t, r.URL.Query())
					go func() {
						for _, one := range happens {
							if by["type"][string(one.Type)] && by["event"][string(one.Action)] {
								if err := json.NewEncoder(w).Encode(one); err != nil {
									t.Error(err)
								}
							}
						}
						synctest.Wait() // until each was told
						c.end(w, enough)
					}()
					return http.StatusOK, news, nil
				})
				told := 0
				err := e.Changes(ctx, func() { told++ })
				if told != all || !errors.Is(err, c.want) || errors.Is(err, engine.ErrUnavailable) != errors.Is(c.want, engine.ErrUnavailable) {
					t.Errorf("it told of %d changes and ended with %v; want %d and %v", told, err, all, c.want)
				}
			})
		})
	}
}
