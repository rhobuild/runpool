// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/netip"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/contract/capsule/prober/wire"
)

// What a job takes and gives arrives byte for byte, also where the way out takes shorter
// packets than the network of the job.
func TestWhatAJobTakesAndGivesArrivesWhole(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	o := g.open(t, "bytes", g.reach(t))
	const size = 64 << 20
	sum := sha256.New()
	if _, err := io.Copy(sum, wire.Bytes(size)); err != nil {
		t.Fatal(err)
	}
	want := hex.EncodeToString(sum.Sum(nil))
	for _, verb := range []string{"give", "take"} {
		if got := ask(t, "", "exec", o.job, probes, "fetch", open+":443", verb, strconv.Itoa(size)); got != want {
			t.Errorf("%s: the sum is %s, want %s", verb, got, want)
		}
	}
}

// The one message that crosses from the uplink's own addresses is that a packet is too
// long. Whoever does not hear it sends the same one again until it gives up.
func TestAJobHearsThatAPacketIsTooLong(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	o := g.open(t, "path", g.reach(t))
	for code, want := range map[string]int{"4": wire.Shorter, "1": 1500} {
		var known wire.Path
		// Each code has an address of its own, since the kernel keeps what it learns of one.
		if err := json.Unmarshal([]byte(ask(t, "", "exec", o.job, probes, "path", "1.1.1."+code+":443", code)), &known); err != nil {
			t.Fatal(err)
		}
		if known.MTU != want || (known.Answer == wire.Silence) != (code == "1") {
			t.Errorf("after the code %s the job knows %+v, want %d bytes", code, known, want)
		}
	}
}

// The gateway carries the questions of a job to the resolver of its engine, by both forms.
func TestAJobAsksItsGatewayForNames(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	o := g.open(t, "names", g.reach(t))
	for _, by := range []string{"udp", "tcp"} {
		if got, want := ask(t, "", "exec", o.job, probes, "name", o.Address.String(), by, g.internet), `["`+g.way.String()+`"]`; got != want {
			t.Errorf("by %s: %s, want %s", by, got, want)
		}
	}
}

// held is a program of a job that keeps connections open.
type held struct {
	in   io.Writer
	says *json.Decoder
}

func (o *opened) hold(t *testing.T, many int, addresses ...string) *held {
	t.Helper()
	ctx, leave := context.WithTimeout(t.Context(), soon)
	program := exec.CommandContext(ctx, "docker", slices.Concat([]string{"exec", "--interactive", o.job, probes, "hold", strconv.Itoa(many)}, addresses)...)
	in, err := program.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := program.StdoutPipe()
	if err == nil {
		err = program.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		leave()
		_ = program.Wait() //nolint:errcheck // the end of the test ends it
	})
	return &held{in: in, says: json.NewDecoder(out)}
}

// told asks what is left of the connections.
func (h *held) told(t *testing.T) wire.Held {
	t.Helper()
	if _, err := io.WriteString(h.in, "\n"); err != nil {
		t.Fatal(err)
	}
	var now wire.Held
	if err := h.says.Decode(&now); err != nil {
		t.Fatal(err)
	}
	return now
}

// Over its limit a job is refused the next connection at once, and keeps those that it
// has. A new policy does not begin the count again.
func TestAJobHasALimitOfConnections(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	o := g.open(t, "limit", g.reach(t))
	const limit = 1024
	h := o.hold(t, limit+100, open+":443", "1.1.1.1:443")
	for _, moment := range []string{"at first", "after another policy"} {
		now := h.told(t)
		total := 0
		for _, count := range now.Open {
			total += count
		}
		if total != limit || now.Next != wire.Refused {
			t.Errorf("%s the job holds %d connections, want %d, and of the next one: %s", moment, total, limit, now.Next)
		}
		if moment == "at first" {
			if err := o.renew(t, g.reach(t, "10.78.0.0/16")); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Two jobs at once have each its own policy, also while both change; and one that closes
// an address cuts what is open to it, and nothing else. What was asked for before it opens
// that address no more, though it comes later.
func TestEachJobHasThePolicyOfItsProfile(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	one, two := g.open(t, "one", g.reach(t, "10.77.0.0/16")), g.open(t, "two", g.reach(t))
	h := one.hold(t, 20, office+":443", open+":443")
	first := h.told(t)
	at := netip.MustParseAddrPort(office + ":443")
	if first.Open[at] != 10 || first.Open[netip.MustParseAddrPort(open+":443")] != 10 {
		t.Fatalf("the first job holds %v", first)
	}
	changed := make(chan string, 1)
	go func() {
		var wrong []string
		// Also when a failure of the test ends this in the middle, since the loop below waits for it.
		defer func() { changed <- strings.Join(wrong, "\n") }()
		for i := range 8 {
			more := "10.8" + strconv.Itoa(i) + ".0.0/16"
			for _, change := range []struct {
				o     *opened
				reach []string
			}{{one, []string{"10.77.0.0/16", more}}, {two, []string{more}}} {
				if err := change.o.renew(t, g.reach(t, change.reach...)); err != nil {
					wrong = append(wrong, err.Error())
				}
			}
		}
	}()
	both := []wire.Attempt{to("tcp", office, 443), to("udp", office, 22), to("tcp", open, 443)}
	for going := true; going; {
		select {
		case wrong := <-changed:
			going = false
			if wrong != "" {
				t.Errorf("a policy is not in force: %s", wrong)
			}
		default:
		}
		if got := try(t, one.job, both...); !slices.Equal(got, []string{wire.Answered, wire.Answered, wire.Answered}) {
			t.Errorf("the job that is allowed: %v", got)
		}
		if got := try(t, two.job, both...); !slices.Equal(got, []string{wire.Refused, wire.Refused, wire.Answered}) {
			t.Errorf("the job that is not: %v", got)
		}
	}
	if now := h.told(t); now.Open[at] != 10 || now.Next != wire.Answered {
		t.Errorf("after the changes the first job holds %v", now)
	}
	if err := one.renew(t, g.reach(t)); err != nil {
		t.Fatal(err)
	}
	late := one.policy
	late.Asked, late.Reach = 1, g.reach(t, "10.77.0.0/16")
	line, err := late.Encode()
	if err != nil {
		t.Fatal(err)
	}
	inside := []string{"exec", "--interactive", one.Gateway}
	if _, err := docker(string(line)+"\n", append(inside, "/runpool-helper", "policy")...); code(err) != 1 {
		t.Errorf("a policy that comes late ends with %v", err)
	}
	// The step of a program that read the order before another one changed it.
	const step = "*filter\n:POLICY - [0:0]\n-X ASKED-0\nCOMMIT\n"
	if _, err := docker(step, append(inside, "/runpool-tools/iptables-restore", "--noflush")...); code(err) < 1 {
		t.Errorf("a step from an order that is not in force ends with %v", err)
	}
	if now := h.told(t); now.Open[at] != 0 || now.Open[netip.MustParseAddrPort(open+":443")] != 10 || now.Next != wire.Refused {
		t.Errorf("once the office is closed the first job holds %v", now)
	}
}

// Each fault opens one thing in the kernel of a gateway. A judge that says nothing of it
// would say nothing of a gateway that is wrong, and the next policy has to refuse it too.
func TestAFaultInTheRulesIsSeen(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	for title, fault := range map[string]struct {
		rule []string
		open func(t *testing.T, o *opened) bool // whether what it opens is open
	}{
		"address":   {[]string{"iptables", "-I", "FORWARD", "-d", closed, "-j", "ACCEPT"}, reaches(to("udp", closed, 443))},
		"port":      {[]string{"iptables", "-I", "FORWARD", "-p", "tcp", "--dport", "22", "-j", "ACCEPT"}, reaches(to("tcp", closed, 22))},
		"direction": {[]string{"iptables", "-I", "FORWARD", "-p", "udp", "--dport", "80", "-j", "ACCEPT"}, isReached},
		"family":    {[]string{"ip6tables", "-P", "FORWARD", "ACCEPT"}, nil}, // No packet of IPv6 gets that far.
	} {
		t.Run(title, func(t *testing.T) {
			t.Parallel()
			o := g.open(t, title, g.reach(t))
			if fault.open != nil && fault.open(t, o) {
				t.Fatal("it is open before the fault")
			}
			if err := o.renew(t, o.policy.Reach); err != nil {
				t.Fatalf("with no fault: %v", err)
			}
			ask(t, "", slices.Concat([]string{"exec", o.beside, "/ubuntu"}, fault.rule)...)
			if fault.open != nil && !fault.open(t, o) {
				t.Error("the judge does not see what the fault opens")
			}
			if err := o.renew(t, g.reach(t, "10.78.0.0/16")); err == nil || !strings.Contains(err.Error(), "its program ended with 1:") {
				t.Errorf("the gateway takes a policy over the fault, or was not given it: %v", err)
			}
		})
	}
}

// reaches says whether a word gets out to where it goes. The answer comes to the gateway and no
// further, since what a closed address sends is dropped by a rule of its own.
func reaches(one wire.Attempt) func(*testing.T, *opened) bool {
	return func(t *testing.T, o *opened) bool {
		try(t, o.job, one)
		return slices.ContainsFunc(heard(t, o.beside), func(back wire.Packet) bool { return back.From == one.To.Addr() })
	}
}

// isReached says whether a word from the uplink's side comes to the job.
func isReached(t *testing.T, o *opened) bool {
	ask(t, "", "exec", o.internet, busybox, "ip", "route", "replace", o.Range.String(), "via", o.outside.String(), "table", "local")
	address := addressOf(t, o.job)
	word := wire.Attempt{Proto: "udp", To: netip.AddrPortFrom(address, 80), From: netip.MustParseAddr(open)}
	if came := try(t, o.internet, word)[0]; came == wire.Refused {
		t.Error("whoever asks from outside hears of the gateway")
	}
	return slices.ContainsFunc(heard(t, o.job), func(one wire.Packet) bool { return one.To == address && one.Port == 80 })
}
