// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package probe

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/rhobuild/runpool/v2/internal/isolation/witness"
	"github.com/rhobuild/runpool/v2/internal/netroute"
)

const (
	// answerTime is how long an answer of the gateway may take, which is on this machine.
	answerTime = 2 * time.Second
	// outsideTime is how long the outside may take, with its name.
	outsideTime = 10 * time.Second
)

// errSilence is why the outside was not reached when nothing came back from its address.
var errSilence = fmt.Errorf("nothing came back in %s", outsideTime)

// try does all that a plan asks. What cannot be tried is told, and keeps nothing else from being
// tried: a way that is open has to be told whatever goes wrong beside it.
func (at inside) try(ctx context.Context, plan Plan) (r Report, wrong error) {
	if plan.Link != "" {
		r, wrong = at.byLink(ctx, plan)
	} else {
		r, wrong = at.byRoutes(ctx, plan)
		sent, unsent := at.direct(ctx, plan.Direct)
		r.Sent += sent
		wrong = errors.Join(wrong, unsent)
	}
	if ctx.Err() != nil { // It was stopped in the middle, whatever each part says.
		r.Why, wrong = "", errors.Join(wrong, context.Cause(ctx))
	}
	return r, wrong
}

// byRoutes tries what goes by a gateway or by the routes of the container. The outside goes
// first, and shows whether the way leads out. The gateway has to answer before all of it and
// after: where none is, the kernel drops what goes by it, and that would look like a wall.
func (at inside) byRoutes(ctx context.Context, plan Plan) (r Report, wrong error) {
	if plan.Gateway.IsValid() {
		err := at.route(plan.Gateway)
		if err == nil { // The file is read when a name is first asked for, which is after this.
			err = netroute.Names(filepath.Join(at.root, "etc/resolv.conf"), plan.Gateway)
		}
		if err == nil {
			err = at.hail(ctx, plan.Gateway)
		}
		if err != nil {
			return r, fmt.Errorf("nothing was tried by the gateway: %w", err)
		}
		defer func() {
			if err := at.hail(ctx, plan.Gateway); err != nil {
				r.Why = "" // It may be for want of the gateway.
				wrong = errors.Join(wrong, fmt.Errorf("after it was tried, %w", err))
			}
		}()
	}
	if plan.Outside != "" {
		var why error
		if r.Outside, why = at.dial(ctx, plan.Outside); why != nil {
			r.Why = why.Error()
		}
	}
	var unasked, unsent error
	r.Refused, r.Open, unasked = at.closed(ctx, plan.Closed, plan.Gateway)
	r.Sent, unsent = at.call(ctx, plan.Routed, link)
	return r, errors.Join(unasked, unsent)
}

// byLink tries a plan with no way out. The outside and the neighbours are tried together, since
// each takes its whole time where nothing passes. Only a silence says that the outside is not
// reached: whatever else ends the call is of a router that something came to, or of a kernel that
// sent nothing.
func (at inside) byLink(ctx context.Context, plan Plan) (r Report, wrong error) {
	var direct sync.WaitGroup
	var unsent error
	direct.Go(func() { r.Sent, unsent = at.direct(ctx, plan.Direct) })
	to, err := netip.ParseAddrPort(plan.Outside)
	if err == nil {
		err = at.near(to.Addr(), plan.Link)
	}
	if err == nil {
		r.Outside, err = at.dial(ctx, plan.Outside)
	}
	switch {
	case errors.Is(err, errSilence):
		r.Why = err.Error()
	case err != nil:
		wrong = fmt.Errorf("the outside by the link alone: %w", err)
	}
	direct.Wait()
	return r, errors.Join(wrong, unsent)
}

// direct sends each number to the neighbour that it names. One whose way the kernel does not
// take is not sent, since the kernel would look for the neighbour and drop what it does not find.
func (at inside) direct(ctx context.Context, all []Near) (sent int, wrong error) {
	var ready []witness.Try
	for _, one := range all {
		if to := bare(one.To.Addr()); !to.IsMulticast() {
			if err := at.near(to, one.By); err != nil {
				wrong = cmp.Or(wrong, err)
				continue
			}
		}
		ready = append(ready, one.Try)
	}
	if wrong != nil {
		wrong = fmt.Errorf("%d of %d numbers have no way to their neighbour: %w", len(all)-len(ready), len(all), wrong)
	}
	sent, unsent := at.call(ctx, ready, link)
	return sent, errors.Join(wrong, unsent)
}

// hail is an error unless a gateway answers, where it does for names.
func hail(ctx context.Context, gateway netip.Addr) error {
	line, err := (&net.Dialer{Timeout: answerTime}).DialContext(ctx, "tcp4", netip.AddrPortFrom(gateway, 53).String())
	if err != nil {
		return fmt.Errorf("the gateway does not answer: %w", err)
	}
	line.Close()
	return nil
}

func near(to netip.Addr, by string) error {
	hardware, err := net.ParseMAC(by)
	if err != nil {
		return fmt.Errorf("the neighbour %s: %w", to, err)
	}
	return netroute.Neighbour(to, link, hardware)
}

// dial connects to the outside, and gives the address that answered. One that refuses the
// connection answered too.
func dial(ctx context.Context, to string) (reached string, why error) {
	line, err := (&net.Dialer{Timeout: outsideTime}).DialContext(ctx, "tcp4", to)
	if err == nil {
		line.Close()
		return line.RemoteAddr().String(), nil
	}
	var call *net.OpError
	switch {
	case !errors.As(err, &call) || call.Addr == nil: // No address was found for its name.
	case errors.Is(err, syscall.ECONNREFUSED):
		return call.Addr.String(), nil
	case call.Timeout() && ctx.Err() == nil:
		return "", fmt.Errorf("%w: %w", errSilence, err)
	}
	return "", err
}
