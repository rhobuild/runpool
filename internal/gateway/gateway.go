// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// maxPolicy is how long a policy may be.
const maxPolicy = 1 << 20

// ApplyTime is how long the rules have to be written and read back. A program that gives
// another policy ends in that time, and whoever waits for it longer hears why it failed.
const ApplyTime = time.Minute

// Settings are those of the kernel that a gateway needs for its networks. It cannot write them
// itself, so whoever makes its container says them. The mask is the kernel's own without the
// bit of "destination unreachable": with that bit, most refusals would be a silence. The last
// one lets a gateway answer at the port of names, for which it has no right.
func Settings() map[string]string {
	return map[string]string{
		"net.ipv4.ip_forward":                 "1",
		"net.ipv6.conf.all.disable_ipv6":      "1",
		"net.ipv4.icmp_ratemask":              "6160",
		"net.ipv4.ip_unprivileged_port_start": "0",
	}
}

// place is where a gateway finds what it works with. A test has one of its own.
type place struct {
	run      program // writes and tells the rules
	links    func() (map[string][]netip.Prefix, error)
	names    string // the file of the servers of names
	resolver string // the one that Docker gives to a container of a network of its own
	listen   func(ctx context.Context, address netip.Addr) (net.PacketConn, net.Listener, error)
}

// inside is the place of a gateway in its container.
func inside() place {
	return place{
		run: programs("/runpool-tools"), links: interfaces, listen: listen,
		names: "/etc/resolv.conf", resolver: "127.0.0.11:53",
	}
}

// Gateway is one gateway, from its first policy to its end.
type Gateway struct {
	in    io.Reader
	words io.Writer
	log   io.Writer
	at    place
}

// New gives the gateway that this program is the first of its container for. in brings its
// first policy, words takes the lines for the controller, and log all the rest.
func New(in io.Reader, words, log io.Writer) Gateway {
	return Gateway{in: in, words: words, log: log, at: inside()}
}

// Run does the whole life of the gateway and gives its exit code. It says that it is ready
// once its rules were read back and it listens for names. A job starts after that word and
// never before: until the rules are written, the kernel passes on whatever comes.
func (g Gateway) Run(ctx context.Context) int {
	if err := g.serve(ctx); err != nil && ctx.Err() == nil {
		return g.Refuse(err)
	}
	return 0 // It was told to end.
}

// Refuse says why the gateway does not serve, and gives the exit code for it.
func (g Gateway) Refuse(why error) int {
	if err := protocol.Say(g.words, protocol.Word{Word: protocol.Failed, Why: why.Error()}); err != nil {
		why = errors.Join(why, err)
	}
	return refuse(g.log, why)
}

func (g Gateway) serve(ctx context.Context) error {
	first, err := g.at.plan(ctx, g.in)
	if err != nil {
		return err
	}
	applying, leave := context.WithTimeout(ctx, ApplyTime)
	defer leave()
	if err := install(applying, g.at.run, first.tables); err != nil {
		return err
	}
	datagrams, streams, err := g.at.listen(ctx, first.own)
	if err != nil {
		return err
	}
	served := make(chan error, 1)
	go func() { served <- newRelay(g.at.resolver).serve(ctx, datagrams, streams) }()
	if err := protocol.Say(g.words, protocol.Word{Word: protocol.Ready, Policy: PolicyVersion}); err != nil {
		return err
	}
	return <-served
}

// Renewal gives another policy to the gateway in whose container it runs.
type Renewal struct {
	in  io.Reader
	log io.Writer
	at  place
}

// NewRenewal takes the policy from in, and says in log why it is not in force.
func NewRenewal(in io.Reader, log io.Writer) Renewal {
	return Renewal{in: in, log: log, at: inside()}
}

// Run brings the gateway to the policy and gives an exit code, which is 0 once the kernel
// holds every rule of it.
func (r Renewal) Run(ctx context.Context) int {
	ctx, leave := context.WithTimeout(ctx, ApplyTime)
	defer leave()
	next, err := r.at.plan(ctx, r.in)
	if err != nil {
		return r.Refuse(err)
	}
	if err := renew(ctx, r.at.run, next); err != nil {
		return r.Refuse(err)
	}
	return 0
}

// Refuse says why the policy is not in force, and gives the exit code for it.
func (r Renewal) Refuse(why error) int { return refuse(r.log, why) }

func refuse(log io.Writer, why error) int {
	_, _ = fmt.Fprintln(log, "runpool-helper:", why) // The code says it too.
	if errors.Is(why, protocol.ErrForm) {
		return protocol.OtherForm
	}
	return 1
}

// plan is what a policy comes to in one gateway.
type plan struct {
	policy Policy
	links  Links
	tables []table
	own    netip.Addr // the address of the gateway on the job's network
}

// given waits for the one line of input that has a policy. The wait ends too when the
// gateway is told to end: its input may stay open with nothing in it. A line with no end was
// cut, and what there is of it says nothing of its form.
func given(ctx context.Context, in io.Reader) ([]byte, error) {
	type answer struct {
		line []byte
		err  error
	}
	came := make(chan answer, 1)
	go func() {
		line, err := bufio.NewReader(io.LimitReader(in, maxPolicy)).ReadBytes('\n')
		came <- answer{line, err}
	}()
	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("no policy came: %w", context.Cause(ctx))
	case a := <-came:
		if a.err != nil {
			return nil, fmt.Errorf("the policy did not come whole: %w after %d bytes", a.err, len(a.line))
		}
		return a.line, nil
	}
}

// plan reads a policy and writes the rules of it for the gateway that is here.
func (at place) plan(ctx context.Context, in io.Reader) (plan, error) {
	line, err := given(ctx, in)
	if err != nil {
		return plan{}, err
	}
	policy, err := DecodePolicy(line)
	if err != nil {
		return plan{}, err
	}
	held, err := at.links()
	if err != nil {
		return plan{}, err
	}
	links, own, err := match(policy, held)
	if err != nil {
		return plan{}, err
	}
	names, err := os.Open(at.names)
	if err != nil {
		return plan{}, err
	}
	defer func() { _ = names.Close() }() // It was only read.
	servers, err := resolvers(names)
	if err != nil {
		return plan{}, err
	}
	return plan{policy: policy, links: links, tables: tables(policy, links, servers), own: own}, nil
}

// listen opens the port of names at one address, in both forms.
func listen(ctx context.Context, address netip.Addr) (net.PacketConn, net.Listener, error) {
	at := netip.AddrPortFrom(address, 53).String()
	datagrams, err := new(net.ListenConfig).ListenPacket(ctx, "udp4", at)
	if err != nil {
		return nil, nil, err
	}
	streams, err := new(net.ListenConfig).Listen(ctx, "tcp4", at)
	if err != nil {
		return nil, nil, errors.Join(err, datagrams.Close())
	}
	return datagrams, streams, nil
}
