// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule_test

import (
	"context"
	"encoding/json"
	"net/netip"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/tools/again"
)

// A controller is on the network of its machine, and it has no right there. It reaches GitHub
// all the same, with the certificates of its image, and the kernel of each machine tells it
// what changes: an address, a route, a rule, and a link that goes down and takes its routes
// along with no word of them. So a network that comes to a machine at work, as that of a VPN
// does, is closed to its jobs. The changes are of the machine, so nothing is beside this test.
func TestAControllerNeedsNoRightOnItsMachine(t *testing.T) {
	g := newGround(t)
	controller := func(how []string, verb ...string) []string {
		return slices.Concat([]string{"run"}, how, []string{"--network", "host", "--user", "0", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
			"--read-only", "--volume", g.prober + ":" + probes + ":ro", "--entrypoint", probes, g.image}, verb)
	}
	err := again.Do(t.Context(), func(why string) { t.Log(why) }, func(context.Context) error {
		_, err := docker("", controller([]string{"--rm"}, "reach", "https://api.github.com/")...)
		return err
	})
	if err != nil {
		t.Errorf("it does not reach GitHub: %v", err)
	}

	change := func(words string) {
		t.Helper()
		if _, err := root("", append([]string{"ip"}, strings.Fields(words)...)...); err != nil {
			t.Fatal(err)
		}
	}
	change("link add runpool-news type dummy")
	t.Cleanup(func() {
		if _, err := root("", "ip", "link", "delete", "runpool-news"); err != nil {
			t.Error(err)
		}
	})
	change("link set runpool-news up")
	t.Cleanup(func() {
		if t.Failed() { // The rule below is of no link, so it does not leave with this one.
			_, _ = root("", "ip", "rule", "delete", "to", "10.212.0.0/16", "table", "100") //nolint:errcheck // it may not be there
		}
	})

	named := name(t, "controller")
	ask(t, "", controller([]string{"--detach", "--name", named}, "networks")...)
	t.Cleanup(func() { tidy(t, "rm", "--force", "--volumes", named) })
	ctx, enough := context.WithTimeout(t.Context(), time.Minute)
	defer enough()
	said := exec.CommandContext(ctx, "docker", "logs", "--follow", named)
	words, err := said.StdoutPipe()
	if err == nil {
		err = said.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		enough()
		_ = said.Wait() //nolint:errcheck // it was killed
	}()
	hears := json.NewDecoder(words)
	var now hostnet.Networks
	if err := hears.Decode(&now); err != nil {
		t.Fatalf("it reads no network: %v: %s", err, written(t, named))
	}
	for _, one := range []struct {
		ip, network string
		is          bool
	}{
		{"address add 10.210.0.1/24 dev runpool-news", "10.210.0.0/24", true},
		{"route add 10.211.0.0/16 dev runpool-news", "10.211.0.0/16", true},
		{"rule add to 10.212.0.0/16 table 100", "10.212.0.0/16", true},
		{"rule delete to 10.212.0.0/16 table 100", "10.212.0.0/16", false},
		{"link set runpool-news down", "10.211.0.0/16", false},
	} {
		change(one.ip)
		network := netip.MustParsePrefix(one.network)
		for slices.Contains(now.Others, network) != one.is {
			if err := hears.Decode(&now); err != nil {
				t.Fatalf("after `ip %s` it does not hear that %s is there = %t: %v. The last that it read is %+v, and it wrote\n%s", one.ip, network, one.is, err, now, written(t, named))
			}
		}
	}
}
