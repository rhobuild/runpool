// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"crypto/tls"
	"errors"
	"maps"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// line is a connection that loses all that goes by it once it is dead, in both ways, and
// tells nobody.
type line struct {
	net.Conn
	dead atomic.Bool
}

func (l *line) Read(p []byte) (int, error) {
	for {
		if n, err := l.Conn.Read(p); err != nil || !l.dead.Load() {
			return n, err
		}
	}
}

func (l *line) Write(p []byte) (int, error) {
	if l.dead.Load() {
		return len(p), nil
	}
	return l.Conn.Write(p)
}

// clientByItself makes a client that is given no transport, so what it does with its
// connections is what the program does. They go to a server in memory that speaks
// HTTP/2, and dialled is told of each one.
func clientByItself(t *testing.T, changed answers, dialled func(*line)) *Client {
	t.Helper()
	secured := answers{open: says(http.StatusOK, strings.Replace(openSession, "http://", "https://", 1))}
	maps.Copy(secured, changed)
	server := serverOf(t, secured)
	server.EnableHTTP2 = true
	to := server.Client().Transport.(*http.Transport)
	client, err := NewClient(ClientConfig{ConfigURL: "https://example.com/acme/app",
		Credential: credential.Secret{Token: secret.Hide(marked + "-credential")}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	own := client.http.Transport.(observed).next.(*http.Transport)
	own.Proxy = nil
	own.TLSClientConfig.RootCAs = to.TLSClientConfig.RootCAs
	own.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := to.DialTLSContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		l := &line{Conn: conn.(*tls.Conn).NetConn()}
		dialled(l)
		return l, nil
	}
	return client
}

// firstDies counts the connections, and the first one dies some time after it opened.
func firstDies(lines *atomic.Int32, after time.Duration) func(*line) {
	return func(l *line) {
		if lines.Add(1) == 1 {
			time.AfterFunc(after, func() { l.dead.Store(true) })
		}
	}
}

// TestADeadConnectionIsAnErrorInTime: a connection that died with nobody told is known
// by its silence, and what is asked next goes by another one. The time is that of the
// bubble, so no computer is too slow for it.
func TestADeadConnectionIsAnErrorInTime(t *testing.T) {
	const inTime = 45 * time.Second
	for name, tc := range map[string]struct {
		use, request string
		quiet        time.Duration // how long nothing went by the connection before the call
		asked        int32         // how many times GitHub heard it
		kind         error
	}{
		"a poll":                     {"next", poll, 0, 1, ErrNoAnswer},
		"a poll that is asked again": {"Receive", poll, 0, 2, nil},
		"a runner":                   {"NewRunner", makeRunner, 0, 1, ErrNoAnswer},
		"a runner, by a connection that was dead": {"NewRunner", makeRunner, 20 * time.Second, 0, ErrNoAnswer},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var asked, lines atomic.Int32
				client := clientByItself(t, answers{tc.request: counted(&asked, inTurn(silent, usual(tc.request)))}, firstDies(&lines, 5*time.Second))
				if err := useOf(t, "RunnerGroupID")(t.Context(), client); err != nil {
					t.Fatal(err)
				}
				<-time.After(tc.quiet)
				begun := time.Now()
				err := useOf(t, tc.use)(t.Context(), client)
				if took := time.Since(begun); took > inTime || !errors.Is(err, tc.kind) || asked.Load() != tc.asked {
					t.Errorf("asked %d times in %s: %v; want it asked %d times in %s at most, and “%v”", asked.Load(), took, err, tc.asked, inTime, tc.kind)
				}
				if err != nil && strings.Contains(asOurs(t, err).Error(), "example.com") {
					t.Errorf("error = %v; want no address in it", err)
				}
				if err := useOf(t, "RunnerGroupID")(t.Context(), client); err != nil || lines.Load() != 2 {
					t.Errorf("what is asked next, by the connection %d: %v; want no error, by the second", lines.Load(), err)
				}
			})
		})
	}
}

// held is how long GitHub holds a poll that has nothing to tell.
const held = 50300 * time.Millisecond

func holding(w http.ResponseWriter, _ *http.Request) {
	<-time.After(held)
	w.WriteHeader(http.StatusAccepted)
}

// TestARepairedPollMayBeHeld: the poll that takes the place of one whose connection died
// is held like any other. A quiet connection is known to be dead at the latest when it
// died after it answered a ping.
func TestARepairedPollMayBeHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var asked, lines atomic.Int32
		client := clientByItself(t, answers{poll: counted(&asked, holding)}, firstDies(&lines, 35*time.Second))
		if err := useOf(t, "Receive")(t.Context(), client); err != nil || asked.Load() != 2 || lines.Load() != 2 {
			t.Errorf("asked %d times by %d connections: %v; want it asked again by a second one, and no error", asked.Load(), lines.Load(), err)
		}
	})
}

// TestALivePollOutlastsThePings: a connection that is quiet for as long as GitHub holds a
// poll is not a dead one.
func TestALivePollOutlastsThePings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var asked, lines atomic.Int32
		client := clientByItself(t, answers{poll: counted(&asked, holding)}, func(*line) { lines.Add(1) })
		begun := time.Now()
		err := useOf(t, "next")(t.Context(), client)
		if took := time.Since(begun); err != nil || took != held || asked.Load() != 1 || lines.Load() != 1 {
			t.Errorf("asked %d times by %d connections in %s: %v; want one poll of %s, and no error", asked.Load(), lines.Load(), took, err, held)
		}
	})
}
