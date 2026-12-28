// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule_test

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/contract/capsule/rules"
)

// save are the programs that tell the rules, by the kind of them.
var save = map[string]string{"IPv4": "iptables-save", "IPv6": "ip6tables-save"}

// A text of rules, by its kind and who read it.
type (
	text  struct{ kind, reader string }
	texts map[text]string
)

// The iptables of Runpool is compared with the one of Ubuntu, by the rules that Docker
// writes with each of them inside a capsule. A program that loses a rule says nothing of
// it, and every service of a job still answers.
func TestTheRulesAreThoseThatUbuntuWrites(t *testing.T) {
	t.Parallel()
	job, files := images(t)
	written := map[string]texts{runpools: {}, ubuntus: {}}
	t.Run("written by", func(t *testing.T) {
		for writer, all := range written {
			t.Run(filepath.Base(writer), func(t *testing.T) {
				t.Parallel()
				in := start(t, job, with(t, files, writer), nil)
				in.ready(t)
				networks(t, in)
				read(t, in.name, all)
			})
		}
	})
	if t.Failed() {
		return
	}
	for _, one := range slices.SortedFunc(maps.Keys(written[runpools]), func(a, b text) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) }) {
		if err := rules.Same(written[ubuntus][one], written[runpools][one], has[one.kind]...); err != nil {
			t.Errorf("the %s rules of Docker, read by %s, of which the first are written by Ubuntu's iptables and the second by Runpool's:\n%v",
				one.kind, one.reader, err)
		}
	}
}

// has is what the rules have to be about, for a comparison to say something.
var has = map[string][]string{
	"IPv4": {"docker0", "all0", "inside0", "alone0", "six0", "routed0", "10.201.0.10:80", "10.201.0.10:81"},
	"IPv6": {"six0", "[fd00:201:3::10]:80"},
}

// networks makes, in the Docker of a capsule, one network of each kind that a job may
// ask for, with a container on it, and ports by TCP and UDP on some and on all
// addresses. All of them have fixed names and addresses.
func networks(t *testing.T, in *capsule) {
	t.Helper()
	inside := func(args ...string) { in.docker(t, args...) }
	container := func(network string, more ...string) {
		inside(slices.Concat([]string{"run", "--detach", "--name", "at-" + network}, more, []string{idle, "/bin/busybox", "sleep", "3600"})...)
	}
	network := func(name, subnet string, more ...string) {
		inside(slices.Concat([]string{"network", "create", "--subnet", subnet, "--opt", "com.docker.network.bridge.name=" + name}, more, []string{name})...)
	}
	in.idle(t)
	container("docker0", "--publish", "18081:80/tcp", "--publish", "127.0.0.1:18082:81/udp")
	network("all0", "10.201.0.0/24")
	container("all0", "--network", "all0", "--ip", "10.201.0.10", "--publish", "18083:80/tcp", "--publish", "18084:81/udp")
	network("inside0", "10.201.1.0/24", "--internal")
	container("inside0", "--network", "inside0", "--ip", "10.201.1.10")
	network("alone0", "10.201.2.0/24", "--opt", "com.docker.network.bridge.enable_icc=false")
	container("alone0", "--network", "alone0", "--ip", "10.201.2.10", "--publish", "18085:80/tcp")
	network("six0", "10.201.3.0/24", "--ipv6", "--subnet", "fd00:201:3::/64")
	container("six0", "--network", "six0", "--ip", "10.201.3.10", "--ip6", "fd00:201:3::10", "--publish", "18086:80/tcp")
	network("routed0", "10.201.4.0/24", "--opt", "com.docker.network.bridge.gateway_mode_ipv4=routed")
	container("routed0", "--network", "routed0", "--ip", "10.201.4.10", "--publish", "18087:80/tcp")
}

// read keeps the rules of a container, as each of the two programs reads them: one that
// reads wrong what it wrote wrong would hide its own fault.
func read(t *testing.T, container string, all texts) {
	t.Helper()
	for reader, folder := range map[string]string{"Runpool's": runpools, "Ubuntu's": ubuntus} {
		t.Logf("%s is %s", reader, ask(t, "", "exec", container, folder+"/iptables", "--version"))
		for kind, program := range save {
			all[text{kind, reader}] = ask(t, "", "exec", container, folder+"/"+program)
		}
	}
}
