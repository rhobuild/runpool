// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package isolation checks that this machine keeps a job in: that it hears none, that no job hears
// another, and that each reaches what its policy allows by its gateway and nothing by any other way.
// Judge says what comes of what was seen, and asks nobody.
package isolation

import (
	"fmt"
	"net/netip"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/isolation/probe"
)

// Property is something that has to hold on a machine before a job begins there. Whoever writes one
// down reads it again with another version, so none of the words changes.
type Property string

const (
	HostHearsNoJob              Property = "host_hears_no_job"
	NetworkIsClosed             Property = "network_is_closed" // it hangs from an interface that sends nothing anywhere
	JobsHearNoOther             Property = "jobs_hear_no_other"
	NothingLeavesWithoutGateway Property = "nothing_leaves_without_gateway"
	GatewayRefusesClosedRanges  Property = "gateway_refuses_closed_ranges"
	GatewayLetsOut              Property = "gateway_lets_out"
	LimitsHold                  Property = "limits_hold"
)

// Failure is a property that does not hold, with what was seen of it for a person.
type Failure struct {
	Property Property
	Text     string
}

// Verdict is what a check found. A machine keeps its jobs in when it has no Failures.
type Verdict struct {
	Failures []Failure // one at most of each property
	// Unheard are the ways by which this machine does not hear a container that nothing keeps in,
	// such as "udp over IPv6", as where its own firewall drops what comes. By those its silence says
	// nothing of a job, and that it hears none rests on NetworkIsClosed alone.
	Unheard []string
	// Left is why the engine still has a container of this check, or of one before, that is of no
	// runner. It is for the log and says nothing of the machine, and the next check tries again.
	Left error
}

// RestsOn says to a person on what a check rests with these ways in its Unheard, or nothing without any.
func RestsOn(unheard []string) string {
	if len(unheard) == 0 {
		return ""
	}
	return fmt.Sprintf(". It rests on the form of the networks alone for %s, by which this machine hears no container, as when its own firewall drops what they send",
		strings.Join(unheard, ", "))
}

// Ran is a probe that said its place. The Report of one that did not come to its end has a Wrong.
type Ran struct {
	Place  probe.Place
	Plan   probe.Plan
	Report probe.Report
}

// Seen is all that a check saw of a machine, and of probes on it that are as strong as a job. One that
// broke off has less, and a probe that never said its place is nil.
type Seen struct {
	Addresses []netip.Addr         // those of the machine
	At        []netip.Addr         // those at which its witness heard itself by both forms
	Links     map[int]hostnet.Link // its interfaces, by their numbers
	Heard     map[string]bool      // of each number that the witness awaited, whether it arrived
	Networks  [2]netip.Prefix      // of the job that is tried and of the one beside it
	Limits    engine.Limits        // to which each probe is to be held

	Control *Ran // on the uplink, where nothing keeps it in
	Open    *Ran // on the network of a job, by its gateway and around it
	Shut    *Ran // there too, once that gateway has ended. It is the second caller of Beside
	Beside  *Ran // on the network of another job, where it listens
}
