// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build linux

// Command prober is what the containers around a gateway do in the tests. One of them
// stands for the internet, which answers by every address, and the others for jobs.
//
//	prober witness PORT…            tells what arrives, and answers at those ports
//	prober heard                    what has arrived at the witness since the last time
//	prober try                      sends the attempts of its input, and tells what came
//	prober hold COUNT ADDRESS…      opens connections, and tells of them at each line
//	prober fetch ADDRESS give COUNT what the server gives, as its SHA-256
//	prober fetch ADDRESS take COUNT what the server took, as its SHA-256
//	prober path ADDRESS CODE        what it knows of the way after that ICMP answer
//	prober name SERVER PROTO NAME   the addresses of a name
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
)

func main() {
	err := run(context.Background(), os.Args[1:], os.Stdin, os.Stdout) //nolint:forbidigo // the first context of the program
	if err != nil {
		fmt.Fprintln(os.Stderr, "prober:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, arguments []string, in io.Reader, out io.Writer) error {
	if len(arguments) == 0 {
		return errors.New("no verb")
	}
	verb, rest := arguments[0], arguments[1:]
	switch {
	case verb == "witness" && len(rest) > 0:
		return witness(ctx, rest)
	case verb == "heard" && len(rest) == 0:
		from, err := new(net.Dialer).DialContext(ctx, "unix", witnessed)
		if err != nil {
			return err
		}
		defer func() { _ = from.Close() }() // It was only read.
		_, err = io.Copy(out, from)
		return err
	case verb == "try" && len(rest) == 0:
		return try(ctx, in, out)
	case verb == "hold" && len(rest) > 1:
		return hold(ctx, rest[0], rest[1:], in, out)
	case verb == "fetch" && len(rest) == 3:
		return fetch(ctx, rest[0], rest[1], rest[2], out)
	case verb == "path" && len(rest) == 2:
		return path(ctx, rest[0], rest[1], out)
	case verb == "name" && len(rest) == 3:
		return name(ctx, rest[0], rest[1], rest[2], out)
	}
	return fmt.Errorf("no such verb, or not so: %q", arguments)
}

func name(ctx context.Context, server, network, asked string, out io.Writer) error {
	resolver := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, net.JoinHostPort(server, "53"))
	}}
	found, err := resolver.LookupNetIP(ctx, "ip4", asked)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(found)
}

// count reads how many bytes are asked for.
func count(text string) (int64, error) { return strconv.ParseInt(text, 10, 64) }
