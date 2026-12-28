// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"net/netip"
	"reflect"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

func ranges(all ...string) (out []netip.Prefix) {
	for _, one := range all {
		out = append(out, netip.MustParsePrefix(one))
	}
	return out
}

func policy() Policy {
	return Policy{
		Version: PolicyVersion, Job: netip.MustParsePrefix("10.1.0.0/24"), Uplink: netip.MustParsePrefix("10.2.0.0/24"),
		Reach: egress.Reach{
			Denied: ranges("10.7.7.0/24", "9.9.9.0/24"), Allowed: ranges("10.7.0.0/16"), Closed: ranges("10.0.0.0/8", "51.3.4.5/32"),
		},
	}
}

func TestAPolicyArrivesAsItWasWritten(t *testing.T) {
	p := policy()
	p.Asked = math.MaxInt64
	text, err := p.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := DecodePolicy(text); err != nil || !reflect.DeepEqual(got, p) {
		t.Errorf("%s arrives as %+v, %v", text, got, err)
	}
}

// takes gives a policy that is written with so many bytes.
func takes(t *testing.T, size int) Policy {
	t.Helper()
	p := policy()
	text, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	// One more range takes from 13 bytes to 21, with its quotes and its comma.
	add := func(long int) {
		address := [4]byte{9, 9, 9, 9}
		for i := range long - 13 {
			address[i%4] = []byte{99, 199}[i/4]
		}
		p.Denied = append(p.Denied, netip.PrefixFrom(netip.AddrFrom4(address), 32))
	}
	left := size - len(text)
	for ; left > 42; left -= 17 {
		add(17)
	}
	add(left / 2)
	add(left - left/2)
	return p
}

// TestAPolicyIsNoLongerThanAGatewayReads, which would not find its end.
func TestAPolicyIsNoLongerThanAGatewayReads(t *testing.T) {
	text, err := takes(t, maxPolicy-1).Encode()
	if err != nil || len(text) != maxPolicy-1 {
		t.Fatalf("one that is read whole is written with %d bytes, %v", len(text), err)
	}
	read, err := protocol.Line(t.Context(), bytes.NewReader(append(text, '\n')), "policy", maxPolicy)
	if err != nil || len(read) != maxPolicy {
		t.Errorf("%d bytes are read, %v", len(read), err)
	}
	if _, err := takes(t, maxPolicy).Encode(); err == nil || errors.Is(err, protocol.ErrForm) {
		t.Errorf("one that is a byte longer: %v", err)
	}
}

// TestAReachThatSomeJobCouldNotHaveIsRefused, though a job with shorter networks could.
func TestAReachThatSomeJobCouldNotHaveIsRefused(t *testing.T) {
	for name, one := range map[string]struct {
		reach egress.Reach
		takes bool
	}{
		"a short one":                 {policy().Reach, true},
		"one with room to spare":      {takes(t, maxPolicy-100).Reach, true},
		"one that has room by a byte": {takes(t, maxPolicy-1).Reach, false},
		"one that closes nothing":     {egress.Reach{}, false},
	} {
		if err := CheckReach(one.reach); (err == nil) != one.takes {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAPolicyThatIsNotWholeIsRefused(t *testing.T) {
	for name, spoil := range map[string]func(*Policy){
		"nothing is closed":        func(p *Policy) { p.Closed = nil },
		"no network of the job":    func(p *Policy) { p.Job = netip.Prefix{} },
		"no network of the uplink": func(p *Policy) { p.Uplink = netip.Prefix{} },
		"both networks are one":    func(p *Policy) { p.Uplink = p.Job },
		"a range of IPv6":          func(p *Policy) { p.Denied = ranges("fd00::/8") },
		"it is before the first":   func(p *Policy) { p.Asked = -1 },
		"every address is denied":  func(p *Policy) { p.Denied = ranges("0.0.0.0/0") },
	} {
		p := policy()
		spoil(&p)
		if text, err := p.Encode(); err == nil {
			t.Errorf("%s: it is written as %s", name, text)
		}
		text, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecodePolicy(text); err == nil || errors.Is(err, protocol.ErrForm) {
			t.Errorf("%s: it is read with %v", name, err)
		}
	}
}

// TestAPolicyOfAnotherFormIsToldApart, since a controller that hears it gives the gateway
// the form that it takes.
func TestAPolicyOfAnotherFormIsToldApart(t *testing.T) {
	later := policy()
	later.Version++
	for name, form := range map[string]any{
		"another version": later,
		"a field more": struct {
			Policy
			Open []string `json:"open"`
		}{policy(), []string{"10.0.0.0/8"}},
		"no policy": nil,
	} {
		text, err := json.Marshal(form)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecodePolicy(text); !errors.Is(err, protocol.ErrForm) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheNetworksOfAGatewayAreNeverOpen(t *testing.T) {
	p := policy()
	p.Allowed = ranges("10.1.0.0/24", "10.2.0.0/24", "10.4.0.0/16")
	for address, open := range map[string]bool{"10.1.0.9": false, "10.2.0.1": false, "10.4.0.1": true, "8.8.8.8": true, "10.5.0.1": false} {
		if p.Allows(netip.MustParseAddr(address)) != open {
			t.Errorf("%s is open: %t", address, !open)
		}
	}
}
