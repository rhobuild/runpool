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

// dockerResolver is the server of names that Docker gives to a container of
// a network of its own.
const dockerResolver = "127.0.0.11:53"

// maxPolicy is how long the line of a policy may be.
const maxPolicy = 1 << 20

// applyTime is how long the rules have to be written and read back.
const applyTime = time.Minute

// Run takes one policy from its input, applies it, and serves until it is
// told to end. It says that it is ready only once the rules were read back
// and both listeners stand; until then, nothing of it answers.
func Run(ctx context.Context, tools string, in io.Reader, out io.Writer) error {
	line, err := bufio.NewReader(io.LimitReader(in, maxPolicy)).ReadBytes('\n')
	if err != nil {
		return fmt.Errorf("no whole policy came: %w", err)
	}
	policy, err := DecodePolicy(line)
	if err != nil {
		return err
	}
	links, err := FindLinks(policy)
	if err != nil {
		return err
	}
	resolvers, err := readResolvers("/etc/resolv.conf")
	if err != nil {
		return err
	}
	applying, cancel := context.WithTimeout(ctx, applyTime)
	defer cancel()
	if err := Apply(applying, Programs(tools), policy, links, resolvers); err != nil {
		return err
	}
	address, err := own(links.Job, policy.Job)
	if err != nil {
		return err
	}
	datagrams, err := new(net.ListenConfig).ListenPacket(ctx, "udp4", address)
	if err != nil {
		return err
	}
	streams, err := new(net.ListenConfig).Listen(ctx, "tcp4", address)
	if err != nil {
		return errors.Join(err, datagrams.Close())
	}
	served := make(chan error, 1)
	go func() { served <- NewRelay(dockerResolver).Serve(ctx, datagrams, streams) }()
	if err := protocol.Say(out, protocol.Word{Word: protocol.Ready}); err != nil {
		return err
	}
	err = <-served
	if ctx.Err() != nil {
		return nil // It was told to end.
	}
	return err
}

func readResolvers(path string) ([]netip.Addr, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }() // It was only read.
	return Resolvers(file)
}

// own is the address of the gateway on the job's network, with the port of
// names.
func own(link string, network netip.Prefix) (string, error) {
	found, err := net.InterfaceByName(link)
	if err != nil {
		return "", err
	}
	held, err := found.Addrs()
	if err != nil {
		return "", err
	}
	for _, address := range held {
		if prefix, err := netip.ParsePrefix(address.String()); err == nil && network.Contains(prefix.Addr()) {
			return netip.AddrPortFrom(prefix.Addr(), 53).String(), nil
		}
	}
	return "", fmt.Errorf("%s has no address in %s", link, network)
}
