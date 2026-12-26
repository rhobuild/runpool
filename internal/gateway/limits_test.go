// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// pipe gives the two ends of a connection that is in memory, so that its
// deadlines go by the clock of the test.
func pipe(t *testing.T) (near, far net.Conn) {
	near, far = net.Pipe()
	t.Cleanup(func() {
		near.Close()
		far.Close()
	})
	return near, far
}

// reading takes what comes to an end of a pipe, as the system does for a peer
// that reads nothing.
func reading(conn net.Conn) { go func() { _, _ = io.Copy(io.Discard, conn) }() }

// alone listens for the one connection that a test hands it.
type alone struct {
	conn chan net.Conn
	end  chan struct{}
}

func (l alone) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conn:
		return conn, nil
	case <-l.end:
		return nil, net.ErrClosed
	}
}
func (l alone) Close() error { return nil }
func (alone) Addr() net.Addr { return &net.TCPAddr{} }

// outside is a connection to a server that the policy allows.
type outside struct{ net.Conn }

var server = netip.MustParseAddr("93.184.216.34")

func (outside) RemoteAddr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.AddrPortFrom(server, 443))
}

// relayTo is a relay whose every name leads to what connect gives, and to a
// server that says nothing when it is nil. None leads out of the test.
func relayTo(t *testing.T, connect func() net.Conn) *Relay {
	if connect == nil {
		connect = func() net.Conn {
			upstream, _ := pipe(t)
			return upstream
		}
	}
	store, _ := policyFile(t, "10.0.0.0/8")
	return &Relay{
		Policy: store,
		Log:    discardLogger(),
		resolve: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{server}, nil
		},
		dialAddr: func(context.Context, netip.Addr, int) (net.Conn, error) { return outside{connect()}, nil },
	}
}

// TestASilentPeerIsLetGo: a connection takes a place that another one of the
// job may need, and a peer that says nothing must not keep it.
func TestASilentPeerIsLetGo(t *testing.T) {
	query := header(0x1234, 1, 0, 30)
	for _, test := range []struct {
		name  string
		limit time.Duration
		wait  func(*testing.T)
	}{
		{"a resolver that takes a datagram", DNSTimeout, func(t *testing.T) {
			up, resolver := pipe(t)
			reading(resolver)
			if answer, err := askUDP(up, query); err == nil {
				t.Errorf("it answered %v", answer)
			}
		}},
		{"a client that asks nothing", DNSTimeout, func(t *testing.T) {
			conn, _ := pipe(t)
			up, _ := pipe(t)
			relayTCP(conn, up)
		}},
		{"a resolver that takes a query", DNSTimeout, func(t *testing.T) {
			conn, client := pipe(t)
			up, resolver := pipe(t)
			reading(resolver)
			go func() { _ = writeDNSMessage(client, query) }()
			relayTCP(conn, up)
		}},
		{"a resolver that is asked for a name", DNSTimeout, func(t *testing.T) {
			relay := relayTo(t, nil)
			relay.resolve = func(ctx context.Context, _ string) ([]netip.Addr, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			if _, err := relay.dial(t.Context(), "example.test", 443); err == nil {
				t.Error("it has a connection")
			}
		}},
		{"a server that takes no connection", DialTimeout, func(t *testing.T) {
			relay := relayTo(t, nil)
			relay.dialAddr = func(ctx context.Context, _ netip.Addr, _ int) (net.Conn, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			if _, err := relay.dial(t.Context(), "example.test", 443); err == nil {
				t.Error("it has a connection")
			}
		}},
		{"the two ends of a tunnel", TunnelIdleTimeout, func(t *testing.T) {
			client, _ := pipe(t)
			upstream, _ := pipe(t)
			tunnelWith(client, upstream, TunnelIdleTimeout, time.Second, alwaysAllowed)
		}},
		{"an end of a tunnel that takes nothing", TunnelIdleTimeout, func(t *testing.T) {
			client, sender := pipe(t)
			upstream, _ := pipe(t)
			go func() { _, _ = sender.Write([]byte("x")) }()
			tunnelWith(client, upstream, TunnelIdleTimeout, time.Hour, alwaysAllowed)
		}},
		{"a server that does not take the first words", TunnelIdleTimeout, func(t *testing.T) {
			client, sender := pipe(t)
			upstream, _ := pipe(t)
			go func() {
				_, _ = sender.Write([]byte("hello"))
				_, _ = io.Copy(io.Discard, sender)
			}()
			reader := bufio.NewReader(client)
			if _, err := reader.Peek(1); err != nil {
				t.Fatal(err)
			}
			relayTo(t, nil).establishTunnel(&hijackedClient{
				conn: client, buffered: bufio.NewReadWriter(reader, bufio.NewWriter(client)),
			}, upstream)
		}},
		{"a server that does not answer", time.Minute, func(t *testing.T) {
			if code := asked(t, get("http://example.test/"), reading); code != http.StatusBadGateway {
				t.Errorf("the job is told %d", code)
			}
		}},
		{"a server that begins no TLS", 15 * time.Second, func(t *testing.T) {
			if code := asked(t, get("https://example.test/"), reading); code != http.StatusBadGateway {
				t.Errorf("the job is told %d", code)
			}
		}},
		{"a server that does not say whether it takes a body", 5 * time.Second, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "http://example.test/", strings.NewReader("body"))
			request.Header.Set("Expect", "100-continue")
			if code := asked(t, request, func(far net.Conn) { answering(t, far) }); code != http.StatusOK {
				t.Errorf("the job is told %d", code)
			}
		}},
		{"a server that is asked nothing more", 90 * time.Second, func(t *testing.T) {
			var left <-chan bool
			asked(t, get("http://example.test/"), func(far net.Conn) { left = answering(t, far) })
			<-left
		}},
		{"a client that says nothing", ReadHeaderTimeout, func(t *testing.T) {
			client := served(t)
			_, _ = io.Copy(io.Discard, client)
		}},
		{"a client that has its answer", IdleTimeout, func(t *testing.T) {
			client := served(t)
			go func() { _, _ = io.WriteString(client, "GET / HTTP/1.1\r\nHost: gateway\r\n\r\n") }()
			_, _ = io.Copy(io.Discard, client)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				test.wait(t)
				if took := time.Since(start); took != test.limit {
					t.Errorf("it was let go after %s; want %s", took, test.limit)
				}
			})
		})
	}
}

func get(url string) *http.Request { return httptest.NewRequest(http.MethodGet, url, nil) }

// asked gives what a job is told of a request, by the code of the answer. The
// server has the far end of the connection that the relay makes.
func asked(t *testing.T, request *http.Request, serve func(far net.Conn)) int {
	relay := relayTo(t, func() net.Conn {
		upstream, far := pipe(t)
		serve(far)
		return upstream
	})
	// The relay looks at the policy again and again, so the time of the test goes
	// on for as long as the request does.
	ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
	defer cancel()
	answer := httptest.NewRecorder()
	relay.ServeHTTP(answer, request.WithContext(ctx))
	return answer.Code
}

// answering is a server that takes one request, whole, and then waits for the
// next one. It says when the relay left.
func answering(t *testing.T, far net.Conn) (left <-chan bool) {
	end := make(chan bool)
	go func() {
		defer close(end)
		request, err := http.ReadRequest(bufio.NewReader(far))
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = io.Copy(io.Discard, request.Body)
		_, _ = io.WriteString(far, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
		_, _ = io.Copy(io.Discard, far)
	}()
	return end
}

// served gives the end of the client of a relay that listens.
func served(t *testing.T) net.Conn {
	client, conn := pipe(t)
	listener := alone{make(chan net.Conn, 1), make(chan struct{})}
	listener.conn <- conn
	if err := relayTo(t, nil).serve(t.Context(), listener); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { close(listener.end) })
	return client
}
