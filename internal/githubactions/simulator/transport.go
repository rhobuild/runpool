// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// Transport carries the requests of a client to the simulator, whatever host
// they name, over a network in memory. Its server ends with the test, and with
// it each call that is still held.
//
// The test calls it inside its bubble.
func (g *GitHub) Transport(t testing.TB) http.RoundTripper {
	t.Helper()
	srv := httptest.NewTestServer(t, g)
	srv.Config.BaseContext = func(net.Listener) context.Context { return t.Context() }
	srv.Config.ConnState = g.open.watch
	transport, ok := srv.Client().Transport.(*http.Transport)
	if !ok {
		t.Fatal("the client of the test server has another transport")
	}
	// Go keeps two idle connections for a host. Each poll of each set needs
	// its own, so with two a long test spends its time in opening them.
	transport.MaxIdleConnsPerHost = 100
	transport.IdleConnTimeout = 90 * time.Second
	return transport
}

// connections are those that clients have open.
type connections struct {
	mu  sync.Mutex
	now map[net.Conn]bool
}

func (c *connections) watch(conn net.Conn, state http.ConnState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if state == http.StateClosed || state == http.StateHijacked {
		delete(c.now, conn)
		return
	}
	if c.now == nil {
		c.now = map[net.Conn]bool{}
	}
	c.now[conn] = true
}

// Connections is how many connections are open. A client that has ended leaves
// none.
func (g *GitHub) Connections() int {
	g.open.mu.Lock()
	defer g.open.mu.Unlock()
	return len(g.open.now)
}
