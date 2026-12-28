// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"syscall"
	"testing"

	"github.com/moby/moby/client"
)

// wire is one end of a connection that can be closed one way alone, as a socket
// can, and that holds nothing: what is written waits until it is read.
type wire struct {
	net.Conn // none: nobody asks for the rest of it
	in       *io.PipeReader
	out      *io.PipeWriter
}

func newWire() (here, there wire) {
	hears, says := io.Pipe()
	heard, said := io.Pipe()
	return wire{in: hears, out: said}, wire{in: heard, out: says}
}

func (w wire) Read(b []byte) (int, error)  { return w.in.Read(b) }
func (w wire) Write(b []byte) (int, error) { return w.out.Write(b) }
func (w wire) CloseWrite() error           { return w.out.Close() }

func (w wire) Close() error {
	w.in.CloseWithError(&net.OpError{Op: "write", Net: "unix", Err: syscall.EPIPE})
	return w.out.Close()
}

func drain(in io.Reader) { _, _ = io.Copy(io.Discard, in) }

// wired is an engine with a connection for each request, those that Docker hands
// over among them: engineOf has none, and would take them to the Docker of this
// machine. At its end each one is given to serve, with its number from one on.
func wired(t *testing.T, serve func(number int, conn wire) (refused error)) *Engine {
	t.Helper()
	number := 0 // no call here asks two things at once
	cli, err := client.New(client.WithAPIVersion("1.57"), client.WithHTTPClient(&http.Client{Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			here, there := newWire()
			number++
			if err := serve(number, there); err != nil {
				return nil, err
			}
			return here, nil
		},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	return &Engine{cli: cli}
}

// serve answers the one request of a connection.
func (s *stock) serve(conn wire) {
	defer conn.Close()
	in := bufio.NewReader(conn)
	r, err := http.ReadRequest(in)
	if err != nil {
		return // whoever asked went away
	}
	status, body, err := s.answer(r)
	if err != nil {
		return
	}
	// Close: as Docker does, which ends a connection that it was asked to end. By one that
	// stays, net/http reads on after a body is closed, and waits for whoever reads it yet:
	// in a bubble that wait has no end.
	answer := http.Response{StatusCode: status, ProtoMajor: 1, ProtoMinor: 1, Header: http.Header{"Content-Type": {"application/json"}}, Close: r.Close}
	if status == http.StatusSwitchingProtocols {
		answer.Header = http.Header{"Connection": {"Upgrade"}, "Upgrade": {"tcp"}}
		if answer.Write(conn) == nil {
			s.other(in, conn)
		}
		return
	}
	if body != nil {
		content, ok := body.(io.Reader)
		if !ok {
			text, _ := json.Marshal(body)
			content = bytes.NewReader(text)
		}
		answer.Body, answer.TransferEncoding, answer.ContentLength = io.NopCloser(content), []string{"chunked"}, -1
	}
	_ = answer.Write(conn) // its reader may have enough
}
