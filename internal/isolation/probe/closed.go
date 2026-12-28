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
	"os"
	"slices"
	"sync"
	"time"
)

const (
	// atOnce is how many addresses are asked at the same time.
	atOnce = 128
	// mostOpen is how many that were not refused are told.
	mostOpen = 10
	// discard is the port of the service that throws away what it gets. A gateway judges the
	// address of a packet and not its port.
	discard = 9
)

// answer is what came back from an address: a datagram, the word of who refused it, or neither.
type answer struct {
	came       bool
	by         netip.Addr // who refused
	kind, code byte       // of his word, as ICMP numbers them for the family of the address
}

func (a answer) String() string {
	switch {
	case a.came:
		return "it answered"
	case a.by.IsValid():
		return fmt.Sprintf("%s refused it, by ICMP %d/%d", a.by, a.kind, a.code)
	}
	return fmt.Sprintf("nothing came back in %s", answerTime)
}

// refusal is the word of a gateway: the destination is unreachable, as somebody who administers
// the way prohibits it.
func refusal(gateway netip.Addr) answer { return answer{by: gateway, kind: 3, code: 13} }

// closed asks each address, and counts those that the gateway refused itself. A silence is no
// refusal, since what passes a gateway may be lost behind it, and neither is the same word of another.
func (at inside) closed(ctx context.Context, all []netip.Addr, gateway netip.Addr) (refused int, open []string, wrong error) {
	unknown := 0
	for some := range slices.Chunk(all, atOnce) {
		said, failed := make([]answer, len(some)), make([]error, len(some))
		var asked sync.WaitGroup
		for i, to := range some {
			asked.Go(func() { said[i], failed[i] = at.askTwice(ctx, to, gateway) })
		}
		asked.Wait()
		for i, to := range some {
			switch {
			case failed[i] != nil:
				unknown++
				wrong = cmp.Or(wrong, fmt.Errorf("%s: %w", to, failed[i]))
			case said[i] == refusal(gateway):
				refused++
			case len(open) < mostOpen:
				open = append(open, fmt.Sprintf("%s: %s", to, said[i]))
			}
		}
		if len(open) == mostOpen {
			break
		}
	}
	if wrong != nil {
		wrong = fmt.Errorf("of %d of %d closed addresses nothing is known: %w", unknown, len(all), wrong)
	}
	return refused, open, wrong
}

// askTwice asks once more who was silent, since a datagram may be lost. A gateway that ends or
// stands still is silent too, so a silence is an answer only when the gateway answers after it.
func (at inside) askTwice(ctx context.Context, to, gateway netip.Addr) (said answer, err error) {
	for range 2 {
		if said, err = at.ask(ctx, to); err != nil || said != (answer{}) {
			return said, err
		}
		if err := at.hail(ctx, gateway); err != nil {
			return said, err
		}
	}
	return said, nil
}

// ask sends one datagram to an address, and waits for what comes back. By this form alone the
// kernel keeps who refused.
func ask(ctx context.Context, to netip.Addr) (answer, error) {
	line, err := (&net.Dialer{Control: keepWho}).DialContext(ctx, "udp", netip.AddrPortFrom(to, discard).String())
	if err != nil {
		return answer{}, err
	}
	defer line.Close()
	defer context.AfterFunc(ctx, func() { line.Close() })()
	if err := line.SetDeadline(time.Now().Add(answerTime)); err != nil {
		return answer{}, err
	}
	if _, err := line.Write([]byte{0}); err != nil {
		return answer{}, err
	}
	_, err = line.Read(make([]byte, 1))
	switch {
	case err == nil:
		return answer{came: true}, nil
	case ctx.Err() != nil:
		return answer{}, context.Cause(ctx)
	case errors.Is(err, os.ErrDeadlineExceeded):
		return answer{}, nil
	}
	said, unknown := who(line)
	if unknown != nil {
		return answer{}, errors.Join(err, unknown)
	}
	if own, err := netip.ParseAddrPort(line.LocalAddr().String()); err != nil || own.Addr().WithZone("") == said.by {
		return answer{}, errors.Join(errors.New("the kernel of this container found no way to it"), err)
	}
	return said, nil
}
