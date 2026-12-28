// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"encoding/json"
	"errors"
	"net/netip"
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

// TestAPolicyThatIsTooLongIsNotWritten, since a gateway would not find its end.
func TestAPolicyThatIsTooLongIsNotWritten(t *testing.T) {
	p := policy()
	if err := CheckReach(p.Reach); err != nil {
		t.Error(err)
	}
	for size := 0; size < maxPolicy; size += len(`"9.9.9.9/32",`) {
		p.Denied = append(p.Denied, netip.MustParsePrefix("9.9.9.9/32"))
	}
	if _, err := p.Encode(); err == nil || errors.Is(err, protocol.ErrForm) || CheckReach(p.Reach) == nil {
		t.Errorf("it is written with %v", err)
	}
}

func TestAPolicyThatIsNotWholeIsRefused(t *testing.T) {
	for name, spoil := range map[string]func(*Policy){
		"nothing is closed":      func(p *Policy) { p.Closed = nil },
		"no network of the job":  func(p *Policy) { p.Job = netip.Prefix{} },
		"both networks are one":  func(p *Policy) { p.Uplink = p.Job },
		"it is before the first": func(p *Policy) { p.Asked = -1 },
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

func TestTheNetworksOfAGatewayAreNeverOpen(t *testing.T) {
	p := policy()
	p.Allowed = ranges("10.1.0.0/24", "10.2.0.0/24", "10.4.0.0/16")
	for address, open := range map[string]bool{"10.1.0.9": false, "10.2.0.1": false, "10.4.0.1": true, "8.8.8.8": true, "10.5.0.1": false} {
		if p.Allows(netip.MustParseAddr(address)) != open {
			t.Errorf("%s is open: %t", address, !open)
		}
	}
}
