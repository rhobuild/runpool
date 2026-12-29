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
//	prober networks                 the networks around it, at once and after each change
//	prober reach URL                asks a server on the internet, and takes any answer
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/rhobuild/runpool/v2/internal/hostnet"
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
	case verb == "networks" && len(rest) == 0:
		return networks(ctx, out)
	case verb == "reach" && len(rest) == 1:
		return reach(ctx, rest[0])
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

// reach asks a server for a page. Whatever it answers will do: its certificate was judged first.
func reach(ctx context.Context, url string) error {
	ctx, enough := context.WithTimeout(ctx, 30*time.Second)
	defer enough()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	return answer.Body.Close()
}

// networks tells what a controller reads each time that it hears of a change.
func networks(ctx context.Context, out io.Writer) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	to := json.NewEncoder(out)
	ended := hostnet.Hear(ctx, func() {
		now, err := hostnet.Read(ctx)
		if err == nil {
			err = to.Encode(now)
		}
		if err != nil {
			stop(err)
		}
	})
	return errors.Join(ended, context.Cause(ctx))
}

// count reads how many bytes are asked for.
func count(text string) (int64, error) { return strconv.ParseInt(text, 10, 64) }
