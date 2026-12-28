// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package witness says which numbers reached this machine, and sends them from wherever it has
// to be known whether they do. The answer is what the witness heard, and never the failure of
// who called: a program that cannot send looks like a wall.
package witness

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"time"
)

const (
	// ports is how many are tried in search of one at which every address hears.
	ports = 4
	// selfTime is how long a number to the machine itself may take, which goes by no wire. A new
	// address of IPv6 hears after up to about two seconds, and the last port is tried after three.
	selfTime = time.Second
)

// Witness listens at every address of this machine, on one port that the system gives, by both
// forms and over both families. It reads one number from each caller, answers nothing, and keeps
// nothing but which of the numbers that it awaits arrived.
type Witness struct {
	ears    *ears
	numbers *numbers
	call    func(ctx context.Context, tries []Try, zone string) (sent int, err error)
	at      []netip.Addr

	once  sync.Once
	heard map[string]bool
	err   error
}

// Listen starts a witness that hears itself, and Close has to end it. own gives every address of
// this machine, as hostnet.Addresses does, and is asked again for each port that is tried. One of
// IPv6 that holds on its link alone has to name its interface. Those of loopback are left out.
//
// The witness calls itself at each address by both forms. That shows that it hears, and that no
// other program has its port at one of them. An address that does not hear stops nothing, since
// the interfaces of containers come and go: At leaves it out. That none of a family hears is an
// error.
func Listen(ctx context.Context, own func(context.Context) ([]netip.Addr, error)) (*Witness, error) {
	return machine{open: open, call: Call, own: func(ctx context.Context) ([]netip.Addr, error) {
		all, err := own(ctx)
		if err != nil {
			return nil, err
		}
		return outside(all)
	}}.listen(ctx)
}

// machine is what a witness asks of the one that it is on.
type machine struct {
	own  func(ctx context.Context) ([]netip.Addr, error)
	open func(ctx context.Context, port uint16) (sockets, error)
	call func(ctx context.Context, tries []Try, zone string) (sent int, err error)
}

// outside leaves loopback out. What is left may be called by others.
func outside(all []netip.Addr) (out []netip.Addr, err error) {
	for _, one := range all {
		one = one.Unmap()
		if one.Is6() && one.IsLinkLocalUnicast() && one.Zone() == "" {
			return nil, fmt.Errorf("the address %s does not name its interface", one)
		}
		if !one.IsLoopback() {
			out = append(out, one)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("this machine has no address but loopback")
	}
	return out, nil
}

func (m machine) listen(ctx context.Context) (*Witness, error) {
	var deaf error
	for port := range ports {
		own, err := m.own(ctx)
		if err != nil {
			return nil, fmt.Errorf("the witness: %w", err)
		}
		s, err := m.open(ctx, 0)
		if err != nil {
			return nil, fmt.Errorf("the witness: %w", err)
		}
		w := &Witness{numbers: &numbers{awaited: map[string]awaited{}}, call: m.call}
		w.ears = hear(s, w.numbers)
		deaf = w.hearItself(ctx, own)
		if ctx.Err() == nil && deaf == nil && (len(w.at) == len(own) || port == ports-1) {
			return w, nil
		}
		w.ears.hangUp()
		missed := w.ears.end()
		if ctx.Err() != nil {
			return nil, fmt.Errorf("the witness: %w", context.Cause(ctx))
		}
		deaf = errors.Join(deaf, missed)
	}
	return nil, fmt.Errorf("the witness: %w", deaf)
}

// hearItself finds the addresses at which it hears by both forms. It is an error that a family
// has some and none of them hears.
//
// A connection goes only to where a datagram arrived. One that nobody takes keeps its place in the
// call until its time is over, and enough of them would leave none for an address that hears.
func (w *Witness) hearItself(ctx context.Context, own []netip.Addr) error {
	at, byUDP := w.hearsAt(ctx, own, UDP)
	at, byTCP := w.hearsAt(ctx, at, TCP)
	for _, one := range own {
		if len(of(one, at)) == 0 {
			return fmt.Errorf("this machine does not hear itself over %s at %s, as when its own firewall drops what it sends to itself: %w", family(one), of(one, own), errors.Join(byUDP, byTCP))
		}
	}
	w.at = at
	return nil
}

// hearsAt gives those of these addresses at which a number arrives by one form, and why one did
// not at the others.
func (w *Witness) hearsAt(ctx context.Context, all []netip.Addr, form Form) (at []netip.Addr, why error) {
	ctx, cancel := context.WithTimeoutCause(ctx, selfTime, fmt.Errorf("a number did not arrive by %s in %s", form, selfTime))
	defer cancel()
	tries := newTries(all, w.Port(), form)
	arrived, why := w.callItself(ctx, tries)
	for _, try := range tries {
		if arrived[try.Number] {
			at = append(at, try.To.Addr())
		}
	}
	return at, why
}

// of gives those that are of the family of one.
func of(one netip.Addr, all []netip.Addr) (same []netip.Addr) {
	for _, address := range all {
		if family(address) == family(one) {
			same = append(same, address)
		}
	}
	return same
}

// callItself calls its own addresses until each number arrived or the context ended, and awaits
// them no more. It is an error that one did not arrive.
func (w *Witness) callItself(ctx context.Context, tries []Try) (arrived map[string]bool, err error) {
	w.numbers.await(tries)
	defer w.numbers.forget(tries)
	calling, stop := context.WithCancel(ctx)
	defer stop()
	called := make(chan error, 1)
	go func() {
		_, err := w.call(calling, tries, "")
		called <- err
	}()
	for _, try := range tries {
		select {
		case <-w.numbers.arrival(try.Number):
		case <-ctx.Done():
		}
	}
	stop() // Nobody waits for a call by a way that leads nowhere.
	why := <-called
	arrived = w.numbers.told()
	if !slices.ContainsFunc(tries, func(one Try) bool { return !arrived[one.Number] }) {
		return arrived, nil
	}
	over := context.Cause(ctx)
	if errors.Is(why, over) {
		why = nil // The call was stopped, and says the same.
	}
	return arrived, errors.Join(over, why)
}

// Port is where it listens.
func (w *Witness) Port() uint16 { return w.ears.sockets.port }

// At gives the addresses at which it heard itself by both forms, in their order.
func (w *Witness) At() []netip.Addr { return slices.Clone(w.at) }

// Expect makes the tries of each address in their order, for its own port, and awaits them: one
// by TCP and then one by UDP. A group has the second alone, since no connection goes to one.
//
// Who hears makes the numbers, and gives them to who sends. So each is awaited before anybody can
// send it, and none comes too early to be known. Once Close began it is too late to expect any.
//
// Nothing is to be expected over a family by which the machine cannot call itself, such as IPv6
// where it is off, not even at a group. Close would be an error, since no silence says anything there.
func (w *Witness) Expect(at []netip.Addr) []Try {
	tries := newTries(at, w.Port(), TCP, UDP)
	w.numbers.await(tries)
	return tries
}

// Close ends the witness, and says of each number that it awaited whether it arrived. What had
// reached its sockets before the call is heard: the witness sends itself a last number by each
// of them, which stands behind whatever waits there, and who is still being read has his time.
//
// With an error a number that did not arrive says nothing, and one that did still arrived.
// Nothing takes time but a last number that does not come and a caller who says nothing, five
// seconds for each. A second call gives the answer of the first.
func (w *Witness) Close(ctx context.Context) (heard map[string]bool, err error) {
	w.once.Do(func() { w.heard, w.err = w.close(ctx) })
	return maps.Clone(w.heard), w.err
}

func (w *Witness) close(ctx context.Context) (map[string]bool, error) {
	defer context.AfterFunc(ctx, w.ears.hangUp)()
	err := w.callLast(ctx)
	if err != nil {
		w.ears.hangUp() // Whatever else comes, the answer is not whole.
	}
	missed := w.ears.end()
	if err == nil {
		err = context.Cause(ctx)
	}
	if err = errors.Join(err, missed); err != nil {
		err = fmt.Errorf("the witness may not have heard all: %w", err)
	}
	return w.numbers.told(), err
}

// callLast sends the last number of each socket that awaits one, to loopback and to every address
// at which the witness heard itself, since another program may have the port at loopback. The
// first to arrive is enough. Loopback comes first: the others may have left, and enough of those
// would keep every place of the call.
func (w *Witness) callLast(ctx context.Context) error {
	ctx, cancel := context.WithTimeoutCause(ctx, callTime, fmt.Errorf("its own last number did not arrive in %s", callTime))
	defer cancel()
	loopbacks := []netip.Addr{netip.AddrFrom4([4]byte{127, 0, 0, 1}), netip.IPv6Loopback()}
	last := newTries(slices.DeleteFunc(loopbacks, func(one netip.Addr) bool { return !w.numbers.over(family(one)) }), w.Port(), TCP, UDP)
	tries := slices.Clone(last)
	for _, address := range w.at {
		for _, one := range last {
			if family(one.To.Addr()) == family(address) {
				tries = append(tries, Try{netip.AddrPortFrom(address, w.Port()), one.Form, one.Number})
			}
		}
	}
	_, err := w.callItself(ctx, tries)
	return err
}
