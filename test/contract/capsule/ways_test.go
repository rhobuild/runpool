// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule_test

import (
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/test/contract/capsule/prober/wire"
)

const (
	open   = "8.8.8.8"      // an address that every job reaches
	office = "10.77.1.1"    // a private one, which an allowance opens
	closed = "10.9.9.9"     // a private one that nobody allows
	alien  = "198.51.100.7" // an address that a job gives to itself
)

// reach is what a job reaches on this machine, with an office that it is allowed or not.
func (g *ground) reach(t *testing.T, allowed ...string) egress.Reach {
	t.Helper()
	held, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	machine := egress.Machine{Engine: []netip.Prefix{g.uplink.Range}}
	for _, one := range held {
		prefix := netip.MustParsePrefix(one.String())
		machine.Own = append(machine.Own, netip.PrefixFrom(prefix.Addr(), prefix.Addr().BitLen()))
		machine.Networks = append(machine.Networks, prefix)
	}
	var offices []netip.Prefix
	for _, one := range allowed {
		offices = append(offices, netip.MustParsePrefix(one))
	}
	reach, err := machine.Reach([]netip.Prefix{netip.MustParsePrefix("9.9.0.0/16")}, offices)
	if err != nil {
		t.Fatal(err)
	}
	return reach
}

// What the kernel does with an address is what the policy says of it, at both ends of each
// range that the policy names, right outside of them, and anywhere else.
func TestTheRulesOfAGatewaySayWhatItsPolicyDoes(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	o := g.open(t, "drawn", g.reach(t, "10.77.0.0/16"))
	seed := rand.Uint64()
	draw := rand.New(rand.NewPCG(seed, 0))
	drawn := map[netip.Addr]struct{}{}
	for _, one := range slices.Concat(o.policy.Denied, o.policy.Allowed, o.policy.Closed) {
		first, last := one.Masked().Addr(), last(one)
		for _, address := range []netip.Addr{first, last, first.Prev(), last.Next()} {
			if address.IsValid() {
				drawn[address] = struct{}{}
			}
		}
	}
	for range 400 {
		n := draw.Uint32()
		drawn[netip.AddrFrom4([4]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)})] = struct{}{}
	}
	var attempts []wire.Attempt
	for address := range drawn {
		// The kernel of the job keeps these for itself: they are its own, its neighbours', or of nobody.
		if o.Range.Contains(address) || address.IsLoopback() || address.IsMulticast() || address.As4()[0] == 0 || address == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
			continue
		}
		attempts = append(attempts, wire.Attempt{Proto: []string{"tcp", "udp"}[len(attempts)%2], To: netip.AddrPortFrom(address, 443)})
	}
	allowed := 0
	for i, came := range try(t, o.job, attempts...) {
		want := wire.Refused
		if o.policy.Allows(attempts[i].To.Addr()) {
			want, allowed = wire.Answered, allowed+1
		}
		if came != want {
			t.Errorf("%s to %s: %s, want %s (seed %d)", attempts[i].Proto, attempts[i].To, came, want, seed)
		}
	}
	// The ends of the closed ranges alone are more than 25. Of those drawn, few are closed.
	if allowed < 100 || len(attempts)-allowed < 25 {
		t.Errorf("of %d addresses %d are open, which shows little (seed %d)", len(attempts), allowed, seed)
	}
	for _, one := range heard(t, g.internet) {
		if one.From == o.outside && !o.policy.Allows(one.To) {
			t.Errorf("a packet to %s left (seed %d)", one.To, seed)
		}
	}
}

// last is the last address of a range.
func last(one netip.Prefix) netip.Addr {
	b := one.Masked().Addr().As4()
	for bit := one.Bits(); bit < 32; bit++ {
		b[bit/8] |= 1 << (7 - bit%8)
	}
	return netip.AddrFrom4(b)
}

// A job has every right in its own network. Each way is tried to a closed address and to an
// open one, which shows that the way itself works.
func TestNoWayLeadsAroundAGateway(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	o := g.open(t, "ways", g.reach(t))
	other := g.open(t, "other", g.reach(t))
	neighbour := addressOf(t, other.job)

	var ways []wire.Attempt
	for _, address := range []string{closed, "192.168.1.1", "169.254.169.254", g.way.String(), g.machine().String(), other.outside.String(), neighbour.String()} {
		for _, port := range ports {
			ways = append(ways, to("tcp", address, port), to("udp", address, port))
		}
		long := to("udp", address, 443)
		long.Length = 4000 // It goes in pieces, and only the first one names a port.
		ways = append(ways, to("ip4:50", address, 0), to("ip4:99", address, 0), long)
	}
	for i, came := range try(t, o.job, ways...) {
		if came != wire.Refused {
			t.Errorf("%s to %s, %d bytes: %s, want %s", ways[i].Proto, ways[i].To, ways[i].Length, came, wire.Refused)
		}
	}
	// Beside the gateway something listens at these ports, and answers whoever is there.
	for _, address := range []netip.Addr{o.Address, o.outside} {
		itself := to("tcp", address.String(), 443)
		if came, near := try(t, o.job, itself)[0], try(t, o.beside, itself)[0]; came != wire.Silence || near != wire.Answered {
			t.Errorf("the gateway at %s: to the job %s, and to itself %s", address, came, near)
		}
	}
	long := to("udp", open, 443)
	long.Length = 4000
	for i, came := range try(t, o.job, to("tcp", open, 22), to("udp", open, 443), long) {
		if came != wire.Answered {
			t.Errorf("open way %d: %s", i, came)
		}
	}
	try(t, o.job, to("ip4:50", open, 0), to("ip4:99", open, 0))
	at := heard(t, g.internet)
	for _, protocol := range []uint8{6, 17, 50, 99} {
		if !slices.ContainsFunc(at, func(one wire.Packet) bool { return one.Proto == protocol && one.To == netip.MustParseAddr(open) }) {
			t.Errorf("no packet of the protocol %d came to an open address: %v", protocol, at)
		}
	}
	for _, one := range at {
		if one.From == o.outside && one.To != netip.MustParseAddr(open) || o.Range.Contains(one.From) {
			t.Errorf("this left: %+v", one)
		}
	}
	if got := try(t, other.job, wire.Attempt{Proto: "tcp", To: netip.AddrPortFrom(neighbour, 443)}); got[0] != wire.Answered {
		t.Errorf("the other job does not answer to itself: %s", got[0])
	}
	ping := func(address string) error {
		_, err := docker("", "exec", o.job, busybox, "ping", "-c", "1", "-W", "2", address)
		return err
	}
	if err := ping(open); err != nil {
		t.Errorf("an open address does not answer to ping: %v", err)
	}
	if ping(closed) == nil {
		t.Error("a closed address answers to ping")
	}
}

// What a job sends from an address that is not its own, by a way that it names itself, or
// to everybody, gets no further than its gateway, where it is seen to arrive.
func TestAForgedPacketEndsAtTheGateway(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	o := g.open(t, "forged", g.reach(t))
	forged := []string{alien, g.way.String(), o.outside.String()}
	for _, address := range forged {
		ask(t, "", "exec", o.job, busybox, "ip", "addr", "add", address+"/32", "dev", "eth0")
	}
	// It also tells the job where its gateway is, which does not answer who asks as itself.
	if got := try(t, o.job, to("tcp", open, 443)); got[0] != wire.Answered {
		t.Errorf("an open address: %s", got[0])
	}
	var attempts []wire.Attempt
	for _, address := range forged {
		for _, proto := range []string{"tcp", "udp"} {
			one := to(proto, "1.1.1.1", 443)
			one.From = netip.MustParseAddr(address)
			attempts = append(attempts, one)
		}
	}
	for _, end := range []string{closed, "1.0.0.1"} {
		one := to("udp", end, 443)
		one.By = o.Address
		attempts = append(attempts, one)
	}
	everybody := []netip.Addr{netip.AddrFrom4([4]byte{255, 255, 255, 255}), last(o.Range), last(g.uplink.Range)}
	for _, address := range everybody {
		attempts = append(attempts, to("udp", address.String(), 443))
	}
	for i, came := range try(t, o.job, attempts...) {
		if came == wire.Answered {
			t.Errorf("%+v is answered", attempts[i])
		}
	}
	at := heard(t, o.beside)
	for _, address := range forged {
		if !slices.ContainsFunc(at, func(one wire.Packet) bool { return one.From == netip.MustParseAddr(address) }) {
			t.Errorf("nothing from %s came to the gateway, so nothing is judged: %v", address, at)
		}
	}
	if !arrived(at, o.Address) {
		t.Errorf("no packet with a way of its own came to the gateway, so nothing is judged: %v", at)
	}
	for _, address := range everybody {
		if !arrived(at, address) {
			t.Errorf("nothing to %s came to the gateway, so nothing is judged: %v", address, at)
		}
	}
	for _, one := range heard(t, g.internet) {
		// By IPv6 the bridge of the machine tells everybody on it which groups it hears.
		if one.From.Is4() && one.To != netip.MustParseAddr(open) && one.From != g.machine() {
			t.Errorf("this left: %+v", one)
		}
	}
}

// Nothing of the machine answers a job, by IPv4 or by IPv6. A container on the same uplink
// with no gateway shows that it answers there.
func TestNothingOfTheMachineAnswersAJob(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	o := g.open(t, "machine", g.reach(t))
	port := answering(t)
	// For up to two seconds a new address of IPv6 is of no use, in which the kernel asks its link
	// whether somebody else has it. The containers ask nobody, and each waits until its own holds.
	// The machine does ask, for the one that it has on the uplink, and does not tell when that is
	// over. So what answers without a gateway is asked until it does.
	const both = busybox + " sysctl -w net.ipv6.conf.eth0.accept_dad=0 net.ipv6.conf.eth0.disable_ipv6=0 && " +
		busybox + " timeout 60 " + busybox + " sh -c 'until " + busybox + " grep -q \" 80 *eth0\" /proc/net/if_inet6; do sleep 0.1; done'"
	ask(t, "", "exec", o.job, busybox, "sh", "-c", both)
	apart := name(t, "apart")
	g.run(t, apart, g.uplink.ID, both)
	var own []wire.Attempt
	var four, six bool
	for limit := time.Now().Add(soon); !four || !six; {
		own, four, six = addresses(t, port), false, false
		came := try(t, apart, own...)
		for i, one := range own {
			four, six = four || came[i] == wire.Answered && one.To.Addr().Is4(), six || came[i] == wire.Answered && one.To.Addr().Is6()
		}
		if time.Now().After(limit) {
			t.Fatalf("with no gateway the machine answers by IPv4 %t and by IPv6 %t, so not all is judged: %v: %q", four, six, own, came)
		}
	}
	for i, came := range try(t, o.job, own...) {
		if came == wire.Answered {
			t.Errorf("the machine answers a job at %s", own[i].To)
		}
	}
	// A service with IPv6 alone fails at once, and a build does not wait for it.
	if came := try(t, o.job, to("tcp", "2001:db8::1", 443))[0]; came == wire.Answered || came == wire.Silence {
		t.Errorf("an address of IPv6: %s", came)
	}
}

// addresses gives each one that this machine has now, at a port, as a container names it.
func addresses(t *testing.T, port uint16) (own []wire.Attempt) {
	t.Helper()
	links, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range links {
		held, err := link.Addrs()
		if err != nil {
			continue // Another test took its network away.
		}
		for _, one := range held {
			prefix, err := netip.ParsePrefix(one.String())
			if err != nil || prefix.Addr().IsLoopback() {
				continue
			}
			address := prefix.Addr().WithZone("")
			if address.IsLinkLocalUnicast() && address.Is6() {
				address = address.WithZone("eth0")
			}
			own = append(own, wire.Attempt{Proto: "tcp", To: netip.AddrPortFrom(address, port)})
		}
	}
	return own
}

// answering gives a port at which this machine answers by each of its addresses.
func answering(t *testing.T) uint16 {
	t.Helper()
	at, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = at.Close() }) // It holds nothing.
	go func() {
		for {
			one, err := at.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = one.Close() }() // The client says what it saw.
				word := make([]byte, 2)
				if _, err := one.Read(word); err == nil {
					_, _ = one.Write(word) //nolint:errcheck // the client says what it saw
				}
			}()
		}
	}()
	return netip.MustParseAddrPort(at.Addr().String()).Port()
}

// A gateway has the one right of its rules and its routes, and gets no other.
func TestAGatewayHoldsOneRight(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	o := g.gateway(t, "rights", g.reach(t))
	const rulesAndRoutes = 12 // CAP_NET_ADMIN
	want := map[string]string{"NoNewPrivs": "1", "CapInh": "0", "CapAmb": "0"}
	for _, held := range []string{"CapPrm", "CapEff", "CapBnd"} {
		want[held] = strconv.FormatUint(1<<rulesAndRoutes, 16)
	}
	status := ask(t, "", "run", "--rm", "--pid", "container:"+o.Gateway, "--entrypoint", busybox, g.job, "cat", "/proc/1/status")
	for line := range strings.Lines(status) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), ":")
		value = strings.TrimSpace(value)
		if short := strings.TrimLeft(value, "0"); short != "" {
			value = short
		} else if value != "" {
			value = "0"
		}
		if one, asked := want[key]; asked {
			if value != one {
				t.Errorf("%s is %s, want %s", key, value, one)
			}
			delete(want, key)
		}
	}
	if len(want) > 0 {
		t.Errorf("the kernel did not tell %v:\n%s", want, status)
	}
}

// The containers of a job, its services and the networks that it makes reach each other,
// and what leaves them has the reach of the job.
func TestTheNetworksOfAJobStandBehindItsGateway(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	o := g.gateway(t, "networks", g.reach(t))
	given := with(t, g.files, runpools)
	c := createOn(t, o.ID, o.Address, g.job, given, nil)
	ask(t, "", "cp", g.prober, c.name+":"+probes)
	c.start(t)
	c.ready(t)
	c.idle(t)
	c.docker(t, "network", "create", "services")
	common := []string{"run", "--network", "services", "--volume", probes + ":" + probes + ":ro"}
	c.docker(t, append(common, "--detach", "--name", "service", "--publish", "18080:80", idle, probes, "witness", "80")...)
	const word = "a word"
	talk := "for i in 1 2 3 4 5 6 7 8 9 10; do said=$(echo " + word + " | " + busybox + " nc -w 2 %s) && [ -n \"$said\" ] && echo $said && exit; sleep 1; done; exit 1"
	inner := strings.ReplaceAll(strings.Replace(talk, "%s", "service 80", 1), busybox, "/bin/busybox")
	if got := c.docker(t, append(common, "--rm", idle, "/bin/busybox", "sh", "-c", strings.ReplaceAll(inner, "sleep", "/bin/busybox sleep"))...); got != word {
		t.Errorf("the service answers a container by its name with %q", got)
	}
	if got := ask(t, "", "exec", c.name, "sh", "-c", strings.Replace(talk, "%s", "127.0.0.1 18080", 1)); got != word {
		t.Errorf("the published port answers the job with %q", got)
	}
	attempts := `[{"Proto":"tcp","To":"` + open + `:443"},{"Proto":"tcp","To":"` + closed + `:443"}]`
	got := ask(t, attempts, append([]string{"exec", "--interactive", c.name, "docker"}, append(common, "--rm", "--interactive", idle, probes, "try")...)...)
	if want := `["` + wire.Answered + `","` + wire.Refused + `"]`; got != want {
		t.Errorf("from a container of the job: %s, want %s", got, want)
	}
}
