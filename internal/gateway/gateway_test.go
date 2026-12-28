// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// stand is the place of a gateway of a test: a kernel that keeps what it is given, and
// listeners that hear nothing.
func stand(t *testing.T, k *kernel) (at place, datagrams, streams *closing) {
	t.Helper()
	names := filepath.Join(t.TempDir(), "resolv.conf")
	if err := os.WriteFile(names, []byte("nameserver 127.0.0.11\n# ExtServers: [10.9.9.9]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	datagrams, streams = &closing{told: make(chan struct{})}, &closing{told: make(chan struct{})}
	return place{
		run: k.run, names: names,
		links: func() (map[string][]netip.Prefix, error) {
			return map[string][]netip.Prefix{links.Job: ranges("10.1.0.2/24"), links.Uplink: ranges("10.2.0.7/24")}, nil
		},
		listen: func(_ context.Context, address netip.Addr) (net.PacketConn, net.Listener, error) {
			if address.String() != "10.1.0.2" {
				return nil, nil, errors.New("it is no address of the job's side")
			}
			return datagrams, streams, nil
		},
	}, datagrams, streams
}

func line(t *testing.T, p Policy) string {
	t.Helper()
	text, err := p.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return string(text) + "\n"
}

// held is an input that stays open after its line, as that of a container may.
func held(t *testing.T, line string) io.Reader {
	t.Helper()
	reader, writer := io.Pipe()
	t.Cleanup(func() { _ = writer.Close() })            // Nobody reads any more.
	go func() { _, _ = io.WriteString(writer, line) }() //nolint:errcheck // a gateway that gets no policy fails its test
	return reader
}

func TestAGatewayIsReadyOnceItsRulesAreInForce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k := newKernel()
		at, datagrams, streams := stand(t, k)
		ctx, end := context.WithCancel(t.Context())
		defer end()
		var words, log bytes.Buffer
		ended := make(chan int, 1)
		go func() { ended <- Gateway{in: held(t, line(t, policy())), words: &words, log: &log, at: at}.Run(ctx) }()
		synctest.Wait()
		if words.String() != `{"word":"ready","policy":1}`+"\n" || log.Len() > 0 {
			t.Errorf("it says %q and logs %q", &words, &log)
		}
		if err := inForce(ctx, k.run, ours(policy())); err != nil {
			t.Error(err)
		}
		end()
		if code := <-ended; code != 0 || !datagrams.closed.Load() || !streams.closed.Load() {
			t.Errorf("told to end, it ends with %d", code)
		}
	})
}

func TestAGatewayThatWaitsForItsPolicyIsToldToEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at, _, _ := stand(t, newKernel())
		ctx, end := context.WithCancel(t.Context())
		var words, log bytes.Buffer
		ended := make(chan int, 1)
		in := held(t, "")
		go func() { ended <- Gateway{in: in, words: &words, log: &log, at: at}.Run(ctx) }()
		synctest.Wait()
		end()
		if code := <-ended; code != 0 || words.Len() > 0 {
			t.Errorf("it ends with %d and says %q", code, &words)
		}
	})
}

// TestAGatewayThatDoesNotServeEnds and says why: with the names of a job lost and its rules
// in force, the job would wait for each of them.
func TestAGatewayThatDoesNotServeEnds(t *testing.T) {
	later := strings.Replace(line(t, policy()), `"version":1`, `"version":2`, 1)
	for name, test := range map[string]struct {
		line  string
		spoil func(*kernel, *place)
		lost  bool // a listener ends while it serves
		ready bool
		code  int
		why   string
	}{
		"the policy is of a later form": {line: later, code: protocol.OtherForm, why: "version 2"},
		"the policy was cut":            {line: `{"version":1,`, code: 1, why: "the policy did not come whole: EOF after 13 bytes"},
		"its rules are not kept": {line: line(t, policy()), code: 1, why: "not in force",
			spoil: func(k *kernel, _ *place) { k.spoil = func(string) string { return "" } }},
		"it is on no network of the job": {line: line(t, policy()), code: 1, why: "the job's side",
			spoil: func(_ *kernel, at *place) {
				at.links = func() (map[string][]netip.Prefix, error) { return nil, nil }
			}},
		"nobody knows whom Docker asks": {line: line(t, policy()), code: 1, why: "no such file",
			spoil: func(_ *kernel, at *place) { at.names += " of another" }},
		"the port of names is taken": {line: line(t, policy()), code: 1, why: "taken",
			spoil: func(_ *kernel, at *place) {
				at.listen = func(context.Context, netip.Addr) (net.PacketConn, net.Listener, error) {
					return nil, nil, errors.New("taken")
				}
			}},
		"a listener ends": {line: line(t, policy()), lost: true, ready: true, code: 1, why: "the relay over"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				k := newKernel()
				at, datagrams, _ := stand(t, k)
				if test.spoil != nil {
					test.spoil(k, &at)
				}
				var words, log bytes.Buffer
				ended := make(chan int, 1)
				go func() {
					ended <- Gateway{in: strings.NewReader(test.line), words: &words, log: &log, at: at}.Run(t.Context())
				}()
				synctest.Wait()
				if test.lost {
					datagrams.lose()
				}
				code := <-ended
				if code != test.code || strings.Contains(words.String(), `"ready"`) != test.ready ||
					!strings.Contains(words.String(), `"failed"`) || !strings.Contains(log.String(), test.why) {
					t.Errorf("it ends with %d, says %q and logs %q", code, &words, &log)
				}
			})
		})
	}
}

func TestAnotherPolicyReachesAGatewayThatRuns(t *testing.T) {
	stricter := policy()
	stricter.Allowed, stricter.Asked = nil, 1
	older := stricter
	older.Asked = First
	for name, test := range map[string]struct {
		line string
		code int
	}{
		"a stricter one":      {line(t, stricter), 0},
		"with no end of line": {strings.TrimSpace(line(t, stricter)), 1},
		"no later one":        {line(t, older), 1},
		"one of a later form": {strings.Replace(line(t, stricter), `"version":1`, `"version":2`, 1), protocol.OtherForm},
		"one of another job":  {strings.Replace(line(t, stricter), "10.1.0.0/24", "10.3.0.0/24", 1), 1},
		"nothing":             {"", 1},
	} {
		t.Run(name, func(t *testing.T) {
			k := newKernel()
			if err := install(t.Context(), k.run, ours(policy())); err != nil {
				t.Fatal(err)
			}
			at, _, _ := stand(t, k)
			var log bytes.Buffer
			code := Renewal{in: strings.NewReader(test.line), log: &log, at: at}.Run(t.Context())
			if code != test.code || (code == 0) != (log.Len() == 0) {
				t.Errorf("it ends with %d and logs %q", code, &log)
			}
			now := policy() // The one before stays in force when the new one is not taken.
			if test.code == 0 {
				now = stricter
			}
			if err := inForce(t.Context(), k.run, ours(now)); err != nil {
				t.Error(err)
			}
		})
	}
}

// TestARenewalEndsInItsTime, which begins before its policy came, or whoever asked for it
// would not hear why it is not in force.
func TestARenewalEndsInItsTime(t *testing.T) {
	for name, comes := range map[string]time.Duration{"no policy comes": time.Hour, "the kernel does not answer": ApplyTime / 2} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				at, _, _ := stand(t, newKernel())
				at.run = func(ctx context.Context, _, _ string, _ ...string) (string, error) {
					<-ctx.Done()
					return "", ctx.Err()
				}
				in, writer := io.Pipe()
				defer func() { _ = in.Close() }() // Nobody reads any more.
				given := line(t, policy())
				time.AfterFunc(comes, func() { _, _ = io.WriteString(writer, given) }) //nolint:errcheck // nobody may read it
				began := time.Now()
				var log bytes.Buffer
				if code := (Renewal{in: in, log: &log, at: at}).Run(t.Context()); code != 1 || log.Len() == 0 || time.Since(began) != ApplyTime {
					t.Errorf("after %s it ends with %d and logs %q", time.Since(began), code, &log)
				}
			})
		})
	}
}

func TestTheProgramsAreThoseOfTheirFolder(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "iptables-save"), []byte("#!/bin/sh\ncat; echo \"$@\"; echo wrong >&2; exit $2\n"), 0o700); err != nil { //nolint:gosec // a program has to run
		t.Fatal(err)
	}
	run := programs(folder)
	if said, err := run(t.Context(), "given ", "iptables-save", "-t", "0"); err != nil || said != "given -t 0\n" {
		t.Errorf("it says %q, %v", said, err)
	}
	if _, err := run(t.Context(), "", "iptables-save", "-t", "3"); err == nil || !strings.HasSuffix(err.Error(), "iptables-save -t 3: exit status 3: wrong") {
		t.Errorf("it fails with %v", err)
	}
	if _, err := run(t.Context(), "", "sh", "-c", "exit 0"); err == nil {
		t.Error("a program of the path was run")
	}
}
