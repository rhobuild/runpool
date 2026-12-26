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

// wired is an engine that asks this stand-in and nobody else.
func (s *stock) wired(t *testing.T) *Engine {
	t.Helper()
	return wired(t, func(_ int, conn wire) error {
		go s.serve(conn, false)
		return nil
	})
}

// serve answers the one request of a connection. A cut answer ends in the middle.
func (s *stock) serve(conn wire, cutIt bool) (whole bool) {
	defer conn.Close()
	in := bufio.NewReader(conn)
	r, err := http.ReadRequest(in)
	if err != nil {
		return true // whoever asked went away
	}
	status, body, err := s.answer(r)
	if err != nil {
		return true // so did he, or Docker did
	}
	// Close: as Docker does, which ends a connection that it was asked to end. By one that
	// stays, net/http reads on after a body is closed, and waits for whoever reads it yet:
	// in a bubble that wait has no end.
	answer := http.Response{StatusCode: status, ProtoMajor: 1, ProtoMinor: 1, Header: http.Header{"Content-Type": {"application/json"}}, Close: r.Close}
	switch content, ok := body.(io.Reader); {
	case status == http.StatusSwitchingProtocols:
		answer.Header = http.Header{"Connection": {"Upgrade"}, "Upgrade": {"tcp"}}
		if answer.Write(conn) == nil && !cutIt {
			s.other(in, conn)
		}
		return !cutIt
	case ok:
		answer.Body = io.NopCloser(content)
	case body != nil:
		text, err := json.Marshal(body)
		if err != nil {
			s.t.Error(err)
		}
		if cutIt {
			text = text[:len(text)/2]
		}
		answer.Body = io.NopCloser(bytes.NewReader(text))
	}
	if answer.Body != nil {
		answer.TransferEncoding, answer.ContentLength = []string{"chunked"}, -1
		if cutIt {
			answer.Body = io.NopCloser(io.MultiReader(answer.Body, cut{io.ErrUnexpectedEOF}))
		}
	}
	_ = answer.Write(conn) // its reader may have enough
	return !cutIt || body == nil
}
