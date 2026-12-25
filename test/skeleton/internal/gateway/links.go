// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
)

// FindLinks finds the two interfaces by the ranges of their networks.
func FindLinks(p Policy) (Links, error) {
	links, err := net.Interfaces()
	if err != nil {
		return Links{}, err
	}
	addresses := make(map[string][]netip.Prefix)
	for _, link := range links {
		held, err := link.Addrs()
		if err != nil {
			return Links{}, fmt.Errorf("%s: %w", link.Name, err)
		}
		for _, address := range held {
			if prefix, err := netip.ParsePrefix(address.String()); err == nil {
				addresses[link.Name] = append(addresses[link.Name], prefix)
			}
		}
	}
	return match(p, addresses)
}

func match(p Policy, addresses map[string][]netip.Prefix) (Links, error) {
	find := func(network netip.Prefix) (string, error) {
		found := ""
		for name, held := range addresses {
			for _, prefix := range held {
				if !network.Contains(prefix.Addr()) {
					continue
				}
				if found != "" && found != name {
					return "", fmt.Errorf("both %s and %s are in %s", found, name, network)
				}
				found = name
			}
		}
		if found == "" {
			return "", fmt.Errorf("no interface is in %s", network)
		}
		return found, nil
	}
	job, err := find(p.Job)
	if err != nil {
		return Links{}, fmt.Errorf("the job's side: %w", err)
	}
	uplink, err := find(p.Uplink)
	if err != nil {
		return Links{}, fmt.Errorf("the uplink's side: %w", err)
	}
	return Links{Job: job, Uplink: uplink}, nil
}

// Resolvers reads, in the file that Docker writes for a container, the
// servers that Docker's resolver asks from inside the container. One written
// as host(…) is asked from the host's network and needs no rule here.
func Resolvers(file io.Reader) ([]netip.Addr, error) {
	var asked []netip.Addr
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		_, list, ok := strings.Cut(lines.Text(), "# ExtServers: [")
		if !ok {
			continue
		}
		list, _, ok = strings.Cut(list, "]")
		if !ok {
			return nil, fmt.Errorf("a list of servers with no end: %q", lines.Text())
		}
		for _, server := range strings.Fields(list) {
			if strings.HasPrefix(server, "host(") {
				continue
			}
			address, err := netip.ParseAddr(server)
			if err != nil {
				return nil, fmt.Errorf("a server that is no address: %w", err)
			}
			if address.Is4() {
				asked = append(asked, address)
			}
		}
	}
	if err := lines.Err(); err != nil {
		return nil, err
	}
	return asked, nil
}
