// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package witness

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"sync"
	"syscall"
	"time"
)

const (
	// numberSize is how many bytes each caller sends.
	numberSize = 16
	// callTime is how long a caller has to give his number, and whoever he calls to take it.
	callTime = 5 * time.Second
	// answerTime is how much of it an address may take to answer a connection. Whoever has it is on
	// this machine. Where a wall holds nobody answers, and each address takes the whole of it.
	answerTime = 2 * time.Second
	// callsAtOnce is half of the callers that a witness reads at once, so two may call it.
	callsAtOnce = callersAtOnce / 2
)

// Form is how a number goes.
type Form string

const (
	TCP Form = "tcp"
	UDP Form = "udp"
)

// Try is one call: a number that is used once, sent to an address in one form. The witness that
// awaits the number makes it.
type Try struct {
	To     netip.AddrPort `json:"to"`
	Form   Form           `json:"form"`
	Number string         `json:"number"` // in hexadecimal
}

// newTries makes one for each address by each of the forms, with a number of its own.
func newTries(at []netip.Addr, port uint16, forms ...Form) []Try {
	var tries []Try
	for _, address := range at {
		address = address.Unmap() // One of IPv4 is called over it, also when it is written as of IPv6.
		for _, form := range forms {
			if form == TCP && address.IsMulticast() {
				continue // No connection goes to a group.
			}
			tries = append(tries, Try{netip.AddrPortFrom(address, port), form, newNumber()})
		}
	}
	return tries
}

func newNumber() string {
	number := make([]byte, numberSize)
	rand.Read(number) // It never fails: it ends the program.
	return hex.EncodeToString(number)
}

// bytes reads the number of a try, which may have come from another program. One that is
// written in another way than here would arrive and not be known.
func (t Try) bytes() ([]byte, error) {
	number, err := hex.DecodeString(t.Number)
	if err != nil || len(number) != numberSize || hex.EncodeToString(number) != t.Number {
		return nil, fmt.Errorf("%q is no number of a witness", t.Number)
	}
	if t.Form != TCP && t.Form != UDP || !t.To.IsValid() {
		return nil, fmt.Errorf("nothing goes to %q by %q", t.To, t.Form)
	}
	return number, nil
}

// Call sends the number of each try. sent is how many the kernel took, by either form, and err
// says why it did not take another: a way that was not tried looks like a wall. Whether one
// arrived is for the witness to say, so a connection that is refused, or that nobody answers, is
// no error. When a try is not one, nothing is sent.
//
// The kernel also takes what it drops later because no neighbour has the address. Who must know
// that the number went out tells the kernel the neighbour before.
//
// zone is the interface of the caller by which it calls each link-local address. With none, each
// of them has to name its own.
//
// Who is called by TCP is waited for until he hangs up, which a witness does once it has read the
// number, but for no longer than five seconds, and for two when he does not answer at all. Only
// some tries go at once, and the others wait.
func Call(ctx context.Context, tries []Try, zone string) (sent int, err error) {
	for _, try := range tries {
		if _, err := try.bytes(); err != nil {
			return 0, err
		}
	}
	sent, err = each(ctx, tries, func(ctx context.Context, try Try) error { return try.send(ctx, zone) })
	if err != nil {
		err = fmt.Errorf("%d of %d numbers were not sent: %w", len(tries)-sent, len(tries), err)
	}
	return sent, err
}

// errNoAnswer is why a try ends whose time is over.
var errNoAnswer = errors.New("nobody answered in time")

// within gives a context that ends after a time because of errNoAnswer. A deadline would not tell
// that time from the one of the caller.
func within(ctx context.Context, limit time.Duration) (context.Context, func()) {
	ctx, end := context.WithCancelCause(ctx)
	over := time.AfterFunc(limit, func() { end(errNoAnswer) })
	return ctx, func() { over.Stop(); end(nil) }
}

// each sends the tries, some of them at once and each in its time. It says how many were sent,
// and what failed first.
func each(ctx context.Context, tries []Try, send func(ctx context.Context, try Try) error) (sent int, failed error) {
	room := make(chan struct{}, callsAtOnce)
	var mu sync.Mutex
	var calls sync.WaitGroup
	for _, try := range tries {
		room <- struct{}{}
		calls.Go(func() {
			ctx, end := within(ctx, callTime)
			defer end()
			err := send(ctx, try)
			if err != nil && ctx.Err() != nil {
				err = context.Cause(ctx) // It was stopped, whatever it met then.
			}
			<-room
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				sent++
			} else if failed == nil {
				failed = err
			}
		})
	}
	calls.Wait()
	return sent, failed
}

// failedHere gives why a connection ended when that is of this machine, as when no port is free,
// no more files may be opened or the caller stopped it. It is nil when an answer refused it, or
// when its time went by with none.
func failedHere(ctx context.Context, why error) error {
	answered := slices.ContainsFunc([]error{
		syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.EPIPE,
		syscall.EHOSTUNREACH, syscall.ENETUNREACH,
		syscall.EACCES,    // of a firewall over IPv6
		syscall.ETIMEDOUT, // of a kernel that waits for less
	}, func(answer error) bool { return errors.Is(why, answer) })
	if answered || errors.Is(context.Cause(ctx), errNoAnswer) {
		return nil
	}
	return why
}

// send is an error when the kernel did not take the number.
func (t Try) send(ctx context.Context, zone string) error {
	number, err := t.bytes()
	if err != nil {
		return err
	}
	to := t.by(zone).String()
	// It sends nothing yet, and fails where this machine has no way to the address. A connection
	// ends there as one that a router refuses.
	datagrams, err := new(net.Dialer).DialContext(ctx, "udp", to)
	if err != nil {
		return err
	}
	defer datagrams.Close()
	if t.Form == UDP {
		_, err = datagrams.Write(number)
		return err
	}
	calling, end := within(ctx, answerTime)
	defer end()
	line, err := new(net.Dialer).DialContext(calling, "tcp", to)
	if err != nil {
		return failedHere(calling, err)
	}
	return failedHere(ctx, give(ctx, line, number))
}

// give says the number to who was called, and waits until he hangs up: what a container has not
// sent yet goes with it.
func give(ctx context.Context, line net.Conn, number []byte) error {
	defer line.Close()
	defer context.AfterFunc(ctx, func() { line.Close() })()
	if _, err := line.Write(number); err != nil {
		return err
	}
	_, err := io.Copy(io.Discard, line)
	return err
}

// by is where the try goes from a machine that has this interface to the link of the address.
func (t Try) by(zone string) netip.AddrPort {
	to := t.To.Addr()
	if zone == "" || !to.IsLinkLocalUnicast() && !to.IsLinkLocalMulticast() {
		return t.To
	}
	return netip.AddrPortFrom(to.WithZone(zone), t.To.Port()) // An address of IPv4 takes none.
}
