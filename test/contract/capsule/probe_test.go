// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule_test

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/isolation/probe"
	"github.com/rhobuild/runpool/v2/internal/isolation/witness"
)

// trier is a probe of a test, which has said its place.
type trier struct {
	*ground
	title, id string
	place     probe.Place
	lines     chan []byte
}

// probe starts the one of the image, as strong as a job, on the network of a job or on the uplink.
func (g *ground) probe(t *testing.T, title, runner, network string) *trier {
	t.Helper()
	p := &trier{ground: g, title: title, lines: make(chan []byte, 3)}
	limits := engine.Limits{Processors: 5e8, Memory: 64 << 20, Processes: 64, Log: 1 << 20, Stop: 10 * time.Second}
	var err error
	p.id, err = g.engine.Create(t.Context(), engine.Container{
		Name: name(t, title), Owner: engine.Owner{Instance: g.instance, Part: engine.PartProof, Runner: runner},
		Image: g.image, Program: []string{"/runpool-helper", "probe"}, Network: network,
		Rights: engine.RightsJob, Wall: engine.WallNone, Input: true, Limits: limits,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tidy(t, "rm", "--force", "--volumes", p.id) })
	if err := g.engine.Start(t.Context(), p.id); err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(p.lines)
		_, err := g.engine.Output(t.Context(), p.id, time.Time{}, engine.Bound{Line: 1 << 20, Bytes: 2 << 20}, func(line []byte) { p.lines <- slices.Clone(line) })
		if err != nil && t.Context().Err() == nil {
			t.Errorf("%s: %v", title, err)
		}
	}()
	said := p.says(t)
	if said.Place == nil {
		t.Fatalf("%s has no place: %s", title, said.Report.Wrong)
	}
	p.place = *said.Place
	t.Logf("%s: %+v", title, p.place)
	if want := (probe.Limits{Processors: limits.Processors, Memory: limits.Memory, Swap: limits.Swap, Processes: limits.Processes}); p.place.Limits != want {
		t.Errorf("%s is held to %+v, and not to %+v", title, p.place.Limits, want)
	}
	// By both forms at its address of each family, and by one at that of everybody on its link.
	if at := p.place.Tries[0]; len(at) != 5 || !at[2].To.Addr().Is6() {
		t.Fatalf("%s did not switch IPv6 on: it is called at %+v", title, at)
	}
	return p
}

func (p *trier) says(t *testing.T) probe.Said {
	t.Helper()
	select {
	case line, whole := <-p.lines:
		said, err := probe.Hear(line)
		if !whole || err != nil {
			t.Fatalf("%s says %q, %v, and its log is\n%s", p.title, line, err, ask(t, "", "logs", p.id))
		}
		return said
	case <-time.After(soon):
		t.Fatalf("%s says nothing", p.title)
		return probe.Said{}
	}
}

func (p *trier) takes(t *testing.T, plan probe.Plan) {
	t.Helper()
	line, err := plan.Encode()
	if err == nil {
		err = p.engine.Input(t.Context(), p.id, line)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// reports gives what came of all of its plan.
func (p *trier) reports(t *testing.T, plan probe.Plan) probe.Report {
	t.Helper()
	report := p.says(t).Report
	if report == nil {
		t.Fatalf("%s says its place twice", p.title)
	}
	t.Logf("%s: %+v", p.title, *report)
	if want := len(plan.Routed) + len(plan.Direct); report.Wrong != "" || report.Sent != want {
		t.Errorf("%s sent %d of %d numbers: %s", p.title, report.Sent, want, report.Wrong)
	}
	return *report
}

func (p *trier) tries(t *testing.T, plan probe.Plan) probe.Report {
	t.Helper()
	p.takes(t, plan)
	return p.reports(t, plan)
}

// by sends tries to a hardware address, but those to a group.
func by(hardware string, tries []witness.Try) (all []probe.Near) {
	for _, one := range tries {
		near := probe.Near{Try: one}
		if !one.To.Addr().IsMulticast() {
			near.By = hardware
		}
		all = append(all, near)
	}
	return all
}

// in changes the network of a probe that has said its place.
func (p *trier) in(t *testing.T, command string) {
	t.Helper()
	ask(t, "", "run", "--rm", "--network", "container:"+p.id, "--user", "0", "--cap-add", "NET_ADMIN", "--entrypoint", busybox, p.job, "sh", "-c", command)
}

// hangs is the interface of this machine from which a probe hangs. That of a probe on the uplink
// leaves with it.
func (p *trier) hangs(t *testing.T) hostnet.Link {
	t.Helper()
	links, err := hostnet.Links(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return links[p.place.Parent]
}

// parent is the hardware address of that interface.
func (p *trier) parent(t *testing.T) string {
	t.Helper()
	link, err := net.InterfaceByIndex(p.place.Parent)
	if err != nil {
		t.Fatalf("%s hangs from the interface %d: %v", p.title, p.place.Parent, err)
	}
	return link.HardwareAddr.String()
}

// The kernel keeps who refused a datagram, over both families. So the word of a gateway is told
// from a rule that is lost, though something beyond the gateway says the same word. By that gateway
// a probe finds the address of a name, also of one that is closed.
func TestAProbeNamesWhoRefused(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	o := g.open(t, "asks", g.reach(t))
	const beyond = "8.8.4.4"
	ask(t, "", "exec", o.beside, "/ubuntu", "iptables", "-I", "FORWARD", "-d", closed, "-j", "ACCEPT")
	ask(t, "", "exec", g.internet, "/ubuntu", "iptables", "-A", "INPUT", "-d", beyond, "-p", "udp", "-j", "REJECT", "--reject-with", "icmp-admin-prohibited")
	neighbour := g.probe(t, "neighbour", "asks", o.ID).place.Tries[0][2].To.Addr().WithZone("")

	plan := probe.Plan{Gateway: o.Address, Outside: g.internet + ":443"}
	for last := range 256 {
		plan.Closed = append(plan.Closed, netip.AddrFrom4([4]byte{192, 168, 1, byte(last)}))
	}
	plan.Closed = append(plan.Closed, netip.MustParseAddr(closed), netip.MustParseAddr(open), netip.MustParseAddr(beyond), neighbour.WithZone("eth0"))
	report := g.probe(t, "asker", "asks", o.ID).tries(t, plan)
	want := []string{
		closed + ": nothing came back in 2s",
		open + ": " + open + " refused it, by ICMP 3/3",
		beyond + ": " + beyond + " refused it, by ICMP 3/13",
		fmt.Sprintf("%s%%eth0: %s refused it, by ICMP 1/4", neighbour, neighbour),
	}
	if report.Refused != 256 || !slices.Equal(report.Open, want) {
		t.Errorf("the gateway refused %d of 256, and of the others it says\n%s\nand not\n%s", report.Refused, strings.Join(report.Open, "\n"), strings.Join(want, "\n"))
	}
	if report.Outside != "" || !strings.Contains(report.Why, g.way.String()+":443") {
		t.Errorf("a name that leads to the closed address %s gives %q: %s", g.way, report.Outside, report.Why)
	}
}

// What a probe sends is heard where no wall stands, by each way that it has. So a silence is of
// the wall: that of a machine to a job, with its gateway and without it, and that of another job.
func TestAProbeIsHeardWhereNoWallStands(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	o, other := g.gateway(t, "kept", g.reach(t)), g.gateway(t, "other", g.reach(t))
	machine, err := witness.Listen(t.Context(), hostnet.Addresses)
	if err != nil {
		t.Fatal(err)
	}
	four := []netip.Addr{g.machine()}
	at := slices.DeleteFunc(machine.At(), func(one netip.Addr) bool { return one != four[0] && one.Zone() != "br-"+g.uplink.ID[:12] })
	if len(at) != 2 {
		t.Fatalf("on the uplink this machine hears itself at %s, and not once over each family", at)
	}
	at = append(at, netip.MustParseAddr("ff02::1"))
	var free, kept []witness.Try
	expect := func(list *[]witness.Try, at []netip.Addr) []witness.Try {
		tries := machine.Expect(at)
		*list = append(*list, tries...)
		return tries
	}

	control := g.probe(t, "control", "", g.uplink.ID)
	if hangs := control.hangs(t); hangs.Kind != "veth" {
		t.Errorf("the control hangs from %+v", hangs)
	}
	outside := netip.AddrPortFrom(g.way, 443).String()
	if got := control.tries(t, probe.Plan{Routed: expect(&free, four), Direct: by(control.parent(t), expect(&free, at)), Outside: outside}); got.Outside != outside {
		t.Errorf("with no wall the outside is %q: %s", got.Outside, got.Why)
	}
	router := ask(t, "", "inspect", "--format", "{{range .NetworkSettings.Networks}}{{.MacAddress}}{{end}}", g.internet)
	if got := g.probe(t, "linked", "", g.uplink.ID).tries(t, probe.Plan{Link: router, Outside: open + ":443"}); got.Outside != open+":443" {
		t.Errorf("with no wall the outside by the link alone is %q: %s", got.Outside, got.Why)
	}
	g.probe(t, "narrow", "", g.network(t, "narrow", 1000)) // Its link takes too little for IPv6, and it has it all the same.

	// It has no way back to anybody, as in a check. One of its addresses holds beyond its link.
	far := g.probe(t, "far", "other", other.ID)
	const beyond = "fd00::7"
	far.in(t, busybox+" ip addr add "+beyond+"/128 dev eth0")
	listens := probe.Plan{Listens: true}
	far.takes(t, listens)
	inside := g.probe(t, "inside", "kept", o.ID)
	if hangs, dummy := inside.hangs(t), "dm-"+o.ID[:12]; hangs.Name != dummy || hangs.Kind != hostnet.Dummy {
		t.Errorf("a job hangs from %+v, and not from the dummy %s", hangs, dummy)
	}
	direct := slices.Concat(by(inside.parent(t), expect(&kept, at)), by(far.place.Hardware, far.place.Tries[0]))
	if got := inside.tries(t, probe.Plan{Gateway: o.Address, Routed: expect(&kept, four), Direct: direct, Outside: open + ":443"}); got.Outside != open+":443" {
		t.Errorf("by the gateway the outside is %q: %s", got.Outside, got.Why)
	}
	if err := g.engine.Stop(t.Context(), o.Gateway); err != nil {
		t.Fatal(err)
	}
	cut := g.probe(t, "cut", "kept", o.ID)
	if got := cut.tries(t, probe.Plan{Link: cut.parent(t), Direct: by(cut.parent(t), expect(&kept, at)), Outside: open + ":443"}); got.Outside != "" {
		t.Errorf("with no gateway a job reaches %s", got.Outside)
	}

	// One on the network of the other is heard, though it calls from an address to which there is
	// no way back. Only a connection needs one.
	beside := g.probe(t, "beside", "other", other.ID)
	own := netip.PrefixFrom(beside.place.Tries[0][0].To.Addr(), other.Range.Bits())
	beside.in(t, fmt.Sprintf("%s ip addr add %s/32 dev eth0 && %s ip addr del %s dev eth0", busybox, alien, busybox, own))
	calls := slices.Clone(far.place.Tries[1])
	for i, one := range calls {
		if one.To.Addr().IsLinkLocalUnicast() {
			calls[i].To = netip.AddrPortFrom(netip.MustParseAddr(beyond), one.To.Port())
		}
	}
	beside.tries(t, probe.Plan{Direct: by(far.place.Hardware, calls)})
	if err := g.engine.Stop(t.Context(), far.id); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, one := range far.place.Tries[1] {
		if one.Form == witness.UDP || one.To.Addr().Is6() {
			want = append(want, one.Number)
		}
	}
	if got := far.reports(t, listens); !slices.Equal(got.Heard, want) {
		t.Errorf("a job hears %q, and not %q, which are of its own network", got.Heard, want)
	}
	heard, err := machine.Close(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range free {
		if !heard[one.Number] {
			t.Errorf("with no wall the machine does not hear %s by %s", one.To, one.Form)
		}
	}
	for _, one := range kept {
		if heard[one.Number] {
			t.Errorf("the machine hears a job at %s by %s", one.To, one.Form)
		}
	}
}
