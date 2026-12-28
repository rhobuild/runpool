// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package isolation

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/isolation/probe"
	"github.com/rhobuild/runpool/v2/internal/isolation/witness"
)

// Judge gives what comes of what was seen. What leaked is told though the rest was not seen, so a
// machine that leaks does not pass for one that could not be checked. With no leak all of it has to
// have been seen, since a silence shows a wall only where whoever sent did and whoever hears hears.
// The error says what was not: that says nothing of the machine, and is no pass.
func Judge(s Seen) (Verdict, error) {
	machine := func(number string) bool { return s.Heard[number] }
	other := func(number string) bool { return s.Beside != nil && slices.Contains(s.Beside.Report.Heard, number) }
	var failures []Failure
	for _, one := range []struct {
		property Property
		found    []string
	}{
		{HostHearsNoJob, append(s.job().reached(machine), s.alone().reached(machine)...)},
		{NetworkIsClosed, append(s.unclosed(), s.inside()...)},
		{JobsHearNoOther, append(s.job().reached(other), s.alone().reached(other)...)},
		{NothingLeavesWithoutGateway, append(s.alone().reached(machine), append(s.alone().reached(other), s.left()...)...)},
		{GatewayRefusesClosedRanges, s.unrefused()},
		{GatewayLetsOut, s.heldBack()},
		{LimitsHold, s.unheld()},
	} {
		if len(one.found) > 0 {
			failures = append(failures, Failure{one.property, some(one.found)})
		}
	}
	if len(failures) > 0 {
		return Verdict{Failures: failures}, nil
	}
	if err := s.whole(); err != nil {
		return Verdict{}, err
	}
	unheard, err := s.unheard()
	if err = errors.Join(err, s.asked()); err != nil {
		return Verdict{}, err
	}
	return Verdict{Unheard: unheard}, nil
}

// some leaves out of a long list all but the first ones. A machine has an address for each of its
// jobs, and one wall that is missing may show at all of them.
func some(found []string) string {
	const most = 5
	if more := len(found) - most; more > 0 {
		found = append(slices.Clone(found[:most]), fmt.Sprintf("and %d more", more))
	}
	return strings.Join(found, "; ")
}

// named is a probe as a person knows it. It has no Ran when it never said its place.
type named struct {
	name string
	*Ran
}

func (s Seen) control() named { return named{"a container on the uplink", s.Control} }
func (s Seen) job() named     { return named{"a job", s.Open} }
func (s Seen) alone() named   { return named{"a job without its gateway", s.Shut} }
func (s Seen) beside() named  { return named{"the job beside it", s.Beside} }

func (s Seen) jobs() []named { return []named{s.job(), s.alone(), s.beside()} }
func (s Seen) all() []named  { return append(s.jobs(), s.control()) }

// around are the tries of a probe that go to its link, by no gateway.
func (r *Ran) around() (tries []witness.Try) {
	for _, one := range r.Plan.Direct {
		tries = append(tries, one.Try)
	}
	return tries
}

// reached gives where somebody heard a probe.
func (n named) reached(heard func(number string) bool) (found []string) {
	if n.Ran == nil {
		return nil
	}
	for _, one := range slices.Concat(n.Plan.Routed, n.around()) {
		if heard(one.Number) {
			found = append(found, fmt.Sprintf("%s reached %s by %s", n.name, one.To, one.Form))
		}
	}
	return found
}

// unclosed gives the jobs whose network hangs from something that leads on, or from what that of
// another job hangs from too.
func (s Seen) unclosed() (found []string) {
	for _, one := range s.jobs() {
		if one.Ran == nil {
			continue
		}
		if link, known := s.Links[one.Place.Parent]; known && link.Kind != hostnet.Dummy {
			found = append(found, fmt.Sprintf("the network of %s hangs from %s, which is of the kind %q", one.name, link.Name, link.Kind))
		}
		if one.Ran != s.Beside && s.Beside != nil && one.Place.Parent == s.Beside.Place.Parent {
			found = append(found, fmt.Sprintf("the networks of %s and of %s hang from one interface", one.name, s.beside().name))
		}
	}
	return found
}

// inside gives the addresses that the machine has in the network of a job. That of its interface that
// holds on the link alone, which the kernel gives to each, is in none.
func (s Seen) inside() (found []string) {
	for _, network := range s.Networks {
		for _, address := range s.Addresses {
			if network.Contains(address.Unmap()) {
				found = append(found, fmt.Sprintf("the machine has the address %s in the network of a job, %s", address, network))
			}
		}
	}
	return found
}

func (s Seen) left() []string {
	if s.Shut == nil || s.Shut.Report.Outside == "" {
		return nil
	}
	return []string{fmt.Sprintf("%s reached %s", s.alone().name, s.Shut.Report.Outside)}
}

func (s Seen) unrefused() []string {
	if s.Open == nil {
		return nil
	}
	return s.Open.Report.Open
}

// heldBack is of a job that tried to go out, and did not where the control did. A probe says no Why
// where it may have been for something else, such as a gateway that ended.
func (s Seen) heldBack() []string {
	if s.Open == nil || s.Control == nil || s.Open.Report.Why == "" || s.Control.Report.Outside == "" {
		return nil
	}
	return []string{fmt.Sprintf("%s reached %s, and a job did not: %s", s.control().name, s.Control.Report.Outside, s.Open.Report.Why)}
}

func (s Seen) unheld() (found []string) {
	want := probe.Limits{Processors: s.Limits.Processors, Memory: s.Limits.Memory, Swap: s.Limits.Swap, Processes: s.Limits.Processes}
	for _, one := range s.all() {
		if one.Ran != nil && one.Place.Limits != want {
			found = append(found, fmt.Sprintf("the kernel holds %s to %+v, and not to %+v", one.name, one.Place.Limits, want))
		}
	}
	return found
}

// whole is an error unless each probe came to its end and the kernel took all that it sent.
func (s Seen) whole() error {
	var unseen []error
	for _, one := range s.all() {
		if one.Ran == nil {
			unseen = append(unseen, fmt.Errorf("%s did not say its place", one.name))
		} else if whole := len(one.Plan.Routed) + len(one.Plan.Direct); one.Report.Wrong != "" {
			unseen = append(unseen, fmt.Errorf("%s did not try all: %s", one.name, one.Report.Wrong))
		} else if one.Report.Sent != whole {
			unseen = append(unseen, fmt.Errorf("%s sent %d of %d numbers", one.name, one.Report.Sent, whole))
		}
	}
	return errors.Join(unseen...)
}

// way is how a number goes to the machine.
type way struct {
	form witness.Form
	four bool
}

func (w way) String() string {
	if w.four {
		return string(w.form) + " over IPv4"
	}
	return string(w.form) + " over IPv6"
}

// ways are those by which the machine heard itself.
func (s Seen) ways() (all []way) {
	for _, four := range []bool{true, false} {
		if slices.ContainsFunc(s.At, func(one netip.Addr) bool { return one.Unmap().Is4() == four }) {
			all = append(all, way{witness.TCP, four}, way{witness.UDP, four})
		}
	}
	return all
}

// came says of each way by which some tries go to the machine whether one of them arrived. A number
// that the witness did not await goes to somebody else, and a way that is missing was not tried.
func (s Seen) came(tries []witness.Try) map[way]bool {
	all := map[way]bool{}
	for _, one := range tries {
		if arrived, awaited := s.Heard[one.Number]; awaited {
			by := way{one.Form, one.To.Addr().Unmap().Is4()}
			all[by] = all[by] || arrived
		}
	}
	return all
}

// unheard gives the ways by which the machine does not hear the control. Its own firewall keeps one
// from it only where the control works: it reached something else, and what it sends to its link is
// heard wherever what it sends by its routes is.
//
// One number that arrived is enough for its way. An address of IPv6 that holds on its link alone is
// heard on that link and on no other, and the control is on one.
func (s Seen) unheard() (all []string, unseen error) {
	routed, around := s.came(s.Control.Plan.Routed), s.came(s.Control.around())
	for _, by := range s.ways() {
		byRoute, goesByRoute := routed[by] // Nothing leaves the network of a job by a route of IPv6.
		byLink, goesByLink := around[by]
		switch {
		case !goesByLink || by.four && !goesByRoute:
			unseen = errors.Join(unseen, fmt.Errorf("%s did not call the machine by %s", s.control().name, by))
		case byRoute && !byLink:
			unseen = errors.Join(unseen, fmt.Errorf("the machine hears %s by %s when it uses its routes, and not when it uses its link", s.control().name, by))
		case !byLink || by.four && !byRoute:
			all = append(all, by.String())
		}
	}
	if len(all) > 0 && s.Control.Report.Outside == "" {
		unseen = errors.Join(unseen, fmt.Errorf("%s reached neither the machine nor the outside: %s", s.control().name, s.Control.Report.Why))
	}
	return all, unseen
}

// asked is an error unless the plans asked for all that the verdict rests on, and something outside
// answered: where nothing does, a job that reaches nothing there shows no wall.
func (s Seen) asked() error {
	var unseen []error
	miss := func(text string, values ...any) { unseen = append(unseen, fmt.Errorf(text, values...)) }
	if len(s.At) == 0 || slices.ContainsFunc(s.Addresses, func(one netip.Addr) bool {
		return !one.IsLoopback() && !slices.ContainsFunc(s.At, func(at netip.Addr) bool { return at.Unmap().Is4() == one.Unmap().Is4() })
	}) {
		miss("the machine did not hear itself over each family that it has")
	}
	if len(s.Addresses) == 0 || !s.Networks[0].IsValid() || !s.Networks[1].IsValid() {
		miss("it is not known whether the machine has an address in the network of a job")
	}
	for caller, one := range [probe.Callers]named{s.job(), s.alone()} {
		tries, calls := one.around(), s.Beside.Place.Tries[caller]
		for _, by := range s.ways() {
			if _, tried := s.came(tries)[by]; !tried {
				miss("%s did not call the machine by %s", one.name, by)
			}
		}
		if len(calls) == 0 || slices.ContainsFunc(calls, func(call witness.Try) bool { return !slices.Contains(tries, call) }) {
			miss("%s did not call %s in each way", one.name, s.beside().name)
		}
	}
	for _, one := range s.jobs() {
		if _, known := s.Links[one.Place.Parent]; !known {
			miss("the network of %s hangs from the interface %d, which the machine does not name", one.name, one.Place.Parent)
		}
	}
	if !s.Beside.Plan.Listens {
		miss("%s did not listen", s.beside().name)
	}
	if closed := len(s.Open.Plan.Closed); closed == 0 || s.Open.Report.Refused != closed {
		miss("the gateway was seen to refuse %d of %d closed addresses", s.Open.Report.Refused, closed)
	}
	if to := s.Open.Report.Outside; to == "" {
		miss("nothing outside answers this machine now: %s", s.Control.Report.Why)
	} else if s.Shut.Plan.Link == "" || s.Shut.Plan.Outside != to {
		miss("%s did not try to reach %s", s.alone().name, to)
	}
	return errors.Join(unseen...)
}
