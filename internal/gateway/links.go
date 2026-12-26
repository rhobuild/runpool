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

// interfaces gives those of this container, by name, with the addresses that each has.
func interfaces() (map[string][]netip.Prefix, error) {
	links, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	all := make(map[string][]netip.Prefix)
	for _, link := range links {
		held, err := link.Addrs()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", link.Name, err)
		}
		for _, address := range held {
			if prefix, err := netip.ParsePrefix(address.String()); err == nil {
				all[link.Name] = append(all[link.Name], prefix)
			}
		}
	}
	return all, nil
}

// match finds the two interfaces by the ranges of their networks, and the address of the
// gateway on the job's.
func match(p Policy, held map[string][]netip.Prefix) (links Links, own netip.Addr, err error) {
	find := func(network netip.Prefix) (string, netip.Addr, error) {
		var link string
		var own netip.Addr
		for name, addresses := range held {
			for _, one := range addresses {
				switch {
				case !network.Contains(one.Addr()):
				case link != "" && link != name:
					return "", netip.Addr{}, fmt.Errorf("both %s and %s are in %s", min(link, name), max(link, name), network)
				case link == "":
					link, own = name, one.Addr()
				}
			}
		}
		if link == "" {
			return "", netip.Addr{}, fmt.Errorf("no interface is in %s", network)
		}
		return link, own, nil
	}
	if links.Job, own, err = find(p.Job); err != nil {
		return Links{}, netip.Addr{}, fmt.Errorf("the job's side: %w", err)
	}
	if links.Uplink, _, err = find(p.Uplink); err != nil {
		return Links{}, netip.Addr{}, fmt.Errorf("the uplink's side: %w", err)
	}
	return links, own, nil
}

// resolvers reads, in the file that Docker writes for a container, the servers that
// Docker's resolver asks from inside the container. One written as host(…) is asked from
// the host's network and needs no rule here.
func resolvers(file io.Reader) ([]netip.Addr, error) {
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
