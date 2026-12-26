// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package job

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/gateway"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/order"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

// The two iptables that are compared, by the name that their files have in
// the lane.
const (
	Static = "static"
	Distro = "ubuntu"
)

// DistroFolder is where Ubuntu's package puts its programs.
const DistroFolder = "/usr/sbin"

// staticFolders are the two places where ours may lie: before the eyes of the
// Docker inside, or beside them.
var staticFolders = []string{order.BinFolder, order.AsideFolder}

// WriterFile says which of the two the Docker of a job wrote its rules with.
const WriterFile = "writer"

// RulesFile is where a job leaves one text of rules: who wrote the rules, who
// read them and of which kind they are.
func RulesFile(writer, reader, kind string) string {
	return "rules-" + writer + "-" + reader + "-" + kind
}

// The kinds of a text of rules.
const (
	Four = "ipv4"
	Six  = "ipv6"
	Ours = "gateway"
)

// Bridges are the networks whose names have to be in the rules of Docker. An
// answer that names none of them is no answer.
var Bridges = []string{"docker0", "skel0", "skel1", "skel2", "skel3", "skel4"}

// SixBridge is the one of them that has IPv6.
const SixBridge = "skel3"

// rules makes networks and ports of every kind that a job may ask for, with
// fixed names and addresses, and leaves the text of the firewall as both
// programs read it.
func (b *bench) rules(ctx context.Context) error {
	if err := b.answer(ctx, step{result.CacheKept, func(context.Context) (string, error) { return kept(Folder) }}); err != nil {
		return err
	}
	if err := b.networks(ctx); err != nil {
		return err
	}
	static, err := staticFolder(staticFolders)
	if err != nil {
		return err
	}
	writer, err := b.writer(ctx, static)
	if err != nil {
		return err
	}
	if err := leave(WriterFile+"-"+writer, writer); err != nil {
		return err
	}
	for reader, folder := range map[string]string{Static: static, Distro: DistroFolder} {
		version, err := b.must(ctx, "sudo", "--non-interactive", folder+"/iptables", "--version")
		if err != nil {
			return err
		}
		if err := leave("version-"+reader, version); err != nil {
			return err
		}
		for kind, program := range map[string]string{Four: "iptables-save", Six: "ip6tables-save"} {
			text, err := b.must(ctx, "sudo", "--non-interactive", folder+"/"+program)
			if err != nil {
				return err
			}
			if err := leave(RulesFile(writer, reader, kind), text+"\n"); err != nil {
				return err
			}
		}
		// A network of its own, so that the gateway's rules meet none of
		// Docker's.
		text, err := b.must(ctx, "sudo", "--non-interactive", "unshare", "--net", order.StandInPath, "gateway-rules", folder)
		if err != nil {
			return err
		}
		if err := leave(RulesFile(writer, reader, Ours), text+"\n"); err != nil {
			return err
		}
	}
	return nil
}

// networks are the default bridge and five more: a common one, an internal
// one, one whose containers do not speak with each other, one with IPv6 and
// one that is routed, with ports by TCP and UDP on some and on all addresses.
func (b *bench) networks(ctx context.Context) error {
	network := func(name, subnet string, more ...string) []string {
		return append(append([]string{"network", "create", "--subnet", subnet, "--opt", "com.docker.network.bridge.name=" + name}, more...), name)
	}
	container := func(name string, more ...string) []string {
		return append(append([]string{"run", "--detach", "--name", "at-" + name}, more...), Busybox, "sleep", "3600")
	}
	for _, arguments := range [][]string{
		container("docker0", "--publish", "18081:80/tcp", "--publish", "127.0.0.1:18082:81/udp"),
		network("skel0", "10.201.0.0/24"),
		container("skel0", "--network", "skel0", "--ip", "10.201.0.10", "--publish", "18083:80/tcp", "--publish", "18084:81/udp"),
		network("skel1", "10.201.1.0/24", "--internal"),
		container("skel1", "--network", "skel1", "--ip", "10.201.1.10"),
		network("skel2", "10.201.2.0/24", "--opt", "com.docker.network.bridge.enable_icc=false"),
		container("skel2", "--network", "skel2", "--ip", "10.201.2.10", "--publish", "18085:80/tcp"),
		network("skel3", "10.201.3.0/24", "--ipv6", "--subnet", "fd00:201:3::/64"),
		container("skel3", "--network", "skel3", "--ip", "10.201.3.10", "--ip6", "fd00:201:3::10", "--publish", "18086:80/tcp"),
		network("skel4", "10.201.4.0/24", "--opt", "com.docker.network.bridge.gateway_mode_ipv4=routed"),
		container("skel4", "--network", "skel4", "--ip", "10.201.4.10", "--publish", "18087:80/tcp"),
	} {
		if _, err := b.docker(ctx, arguments...); err != nil {
			return err
		}
	}
	return nil
}

// staticFolder finds where our program lies in this capsule.
func staticFolder(folders []string) (string, error) {
	for _, folder := range folders {
		if _, err := os.Stat(filepath.Join(folder, "iptables")); err == nil {
			return folder, nil
		}
	}
	return "", errors.New("the capsule holds no static iptables")
}

// writer says which program the Docker inside finds first, by the list of
// folders in its own environment.
func (b *bench) writer(ctx context.Context, static string) (string, error) {
	pid, err := b.must(ctx, "pidof", "dockerd")
	if err != nil {
		return "", err
	}
	environment, err := b.must(ctx, "sudo", "--non-interactive", "cat", "/proc/"+pid+"/environ")
	if err != nil {
		return "", err
	}
	path := ""
	for one := range strings.SplitSeq(environment, "\x00") {
		if text, ok := strings.CutPrefix(one, "PATH="); ok {
			path = text
		}
	}
	return firstWriter(path, static, func(folder string) bool {
		_, err := os.Stat(filepath.Join(folder, "iptables"))
		return err == nil
	})
}

func firstWriter(path, static string, has func(folder string) bool) (string, error) {
	for folder := range strings.SplitSeq(path, ":") {
		switch {
		case !has(folder):
		case folder == static:
			return Static, nil
		default:
			return Distro, nil
		}
	}
	return "", fmt.Errorf("no iptables is in the folders of Docker: %q", path)
}

func leave(name, text string) error {
	return atomicfile.Replace(filepath.Join(Folder, name), []byte(text), 0o644, -1, -1)
}

// example is a policy with fixed values, for the comparison of the two
// programs. What it closes is of no matter but for the form of its rules.
func example() (gateway.Policy, gateway.Links, []netip.Addr) {
	policy := gateway.Policy{
		Version: gateway.PolicyVersion, Connections: 1024,
		Job: netip.MustParsePrefix("10.202.0.0/24"), Uplink: netip.MustParsePrefix("10.202.1.0/24"),
		Closed: []netip.Prefix{
			netip.MustParsePrefix("10.0.0.0/8"),
			netip.MustParsePrefix("10.202.2.3/32"),
		},
	}
	return policy, gateway.Links{Job: "job0", Uplink: "up0"}, []netip.Addr{netip.MustParseAddr("10.202.3.4")}
}

// absent is a rule that nothing writes.
var absent = []string{"--table", "filter", "--check", "FORWARD", "--source", "10.202.4.0/24", "--jump", "DROP"}

// GatewayRules writes the gateway's rules of the example with the programs of
// a folder, reads them back as the gateway does, asks for one that is not
// there, and gives the text of IPv4: that of IPv6 is three policies, which
// were read back. It has to run in a network of its own.
func GatewayRules(ctx context.Context, folder string, out io.Writer) error {
	run := gateway.Programs(folder)
	policy, links, resolvers := example()
	if err := gateway.Apply(ctx, run, policy, links, resolvers); err != nil {
		return err
	}
	code, err := gateway.Code(ctx, folder, "iptables", absent...)
	if err != nil {
		return err
	}
	if code != 1 {
		return fmt.Errorf("asked for a rule that is not there, iptables ends with %d and not 1", code)
	}
	text, err := run(ctx, "", "iptables-save")
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, text)
	return err
}
