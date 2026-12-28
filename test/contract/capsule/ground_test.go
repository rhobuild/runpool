// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule_test

import (
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	maker "github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	adapter "github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/test/contract/capsule/prober/wire"
)

// The ports at which the internet of a test answers, and so does each job.
var ports = []uint16{22, 80, 443, 9418}

const (
	busybox = "/usr/bin/busybox"
	probes  = "/prober" // where the program of these tests is in a container
	mtu     = 1400      // of the uplink, under that of a job's network, as a tunnel has it
)

// ground is an uplink with an internet of its own: a container on it answers by every
// address, and the gateways have it as their way out. So each address gives a yes or a no,
// and no packet of a job leaves the machine.
type ground struct {
	engine     engine.Engine
	instance   string
	image, job string // the image of Runpool, by its ID, and that of a job
	files      string
	prober     string
	uplink     engine.Network
	internet   string // the container
	way        netip.Addr
}

// prober is the program of these tests for the machine of the engine, which is this one.
var prober = sync.OnceValues(func() ([]byte, error) {
	folder, err := os.MkdirTemp("", "runpool-prober-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(folder) }() // what stays is in the temporary folder
	path := filepath.Join(folder, "prober")
	build := exec.Command("go", "build", "-o", path, "./prober")
	build.Env = append(os.Environ(), "GOOS=linux", "CGO_ENABLED=0")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

func newGround(t *testing.T) *ground {
	t.Helper()
	job, files := images(t)
	program, err := prober()
	if err != nil {
		t.Fatal(err)
	}
	g := &ground{instance: name(t, "ground"), job: job, files: files, prober: filepath.Join(t.TempDir(), "prober"), internet: name(t, "internet")}
	if err := os.WriteFile(g.prober, program, 0o755); err != nil {
		t.Fatal(err)
	}
	client, err := adapter.NewEngine(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	g.engine, g.image = client, ask(t, "", "image", "inspect", "--format", "{{.Id}}", os.Getenv(contract))

	g.uplink.ID = g.network(t, "uplink", mtu)
	g.uplink.Range = rangeOf(t, g.uplink.ID)

	g.run(t, g.internet, g.uplink.ID, busybox+" ip route del default && "+
		busybox+" ip route add "+g.uplink.Range.String()+" dev eth0 table local && "+
		busybox+" ip route add local 0.0.0.0/0 dev lo table local scope host")
	g.way = addressOf(t, g.internet)
	return g
}

// network makes an uplink of the instance, and gives its ID. That of an instance keeps its
// containers from each other. This one does not, since what stands for the internet is on it too.
func (g *ground) network(t *testing.T, of string, mtu int) string {
	t.Helper()
	command := []string{"network", "create", "--opt", "com.docker.network.driver.mtu=" + strconv.Itoa(mtu)}
	for key, value := range (engine.Owner{Instance: g.instance, Part: engine.PartUplink}).Labels() {
		command = append(command, "--label", key+"="+value)
	}
	id := ask(t, "", append(command, name(t, of))...)
	t.Cleanup(func() { tidy(t, "network", "rm", id) })
	return id
}

// run starts a container that does what a shell is told and then answers at the ports. It
// may do in its own networks all that a job may.
func (g *ground) run(t *testing.T, named, network, first string) {
	t.Helper()
	answer := []string{"exec", probes, "witness"}
	for _, port := range ports {
		answer = append(answer, strconv.Itoa(int(port)))
	}
	ask(t, "", "run", "--detach", "--name", named, "--network", network, "--privileged", "--user", "0", "--volume", g.prober+":"+probes+":ro",
		"--entrypoint", busybox, g.job, "sh", "-c", first+" && "+strings.Join(answer, " "))
	t.Cleanup(func() { tidy(t, "rm", "--force", "--volumes", named) })
	for limit := time.Now().Add(soon); ; time.Sleep(100 * time.Millisecond) { //nolint:forbidigo // the container of another program
		_, err := docker("", "exec", named, probes, "heard")
		if err == nil {
			return
		}
		if running := ask(t, "", "inspect", "--format", "{{.State.Running}}", named); running != "true" || time.Now().After(limit) {
			t.Fatalf("%s does not answer: %v: %s", named, err, ask(t, "", "logs", named))
		}
	}
}

// addressOf is that of a container on its one network.
func addressOf(t *testing.T, container string) netip.Addr {
	t.Helper()
	address, err := netip.ParseAddr(ask(t, "", "inspect", "--format", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", container))
	if err != nil {
		t.Fatal(err)
	}
	return address
}

// opened is the network of one job with its gateway, and what stands for the job on it.
type opened struct {
	*ground
	engine.JobNetwork
	runner  string
	policy  gateway.Policy
	job     string     // a container that has every right, as a job has inside its capsule
	beside  string     // one in the networks of the gateway, which hears all that reaches it
	outside netip.Addr // that of the gateway on the uplink
}

// open opens the network of a job and starts what stands for it.
func (g *ground) open(t *testing.T, runner string, reach egress.Reach) *opened {
	t.Helper()
	o := g.gateway(t, runner, reach)
	o.job, o.beside = name(t, runner+"-job"), name(t, runner+"-beside")
	g.run(t, o.job, o.ID, busybox+" ip route replace default via "+o.Address.String())
	g.run(t, o.beside, "container:"+o.Gateway, "true")
	return o
}

// gateway opens the network of a job with a gateway that is ready.
func (g *ground) gateway(t *testing.T, runner string, reach egress.Reach) *opened {
	t.Helper()
	o := &opened{ground: g, runner: runner}
	named := name(t, runner)
	t.Cleanup(func() {
		tidy(t, "rm", "--force", "--volumes", named)
		tidy(t, "network", "rm", named)
	})
	var err error
	o.JobNetwork, err = g.engine.OpenJobNetwork(t.Context(), g.uplink, engine.Container{
		Name: named, Owner: engine.Owner{Instance: g.instance, Part: engine.PartGateway, Runner: runner},
		Image: g.image, Program: []string{"/runpool-helper", "gateway"}, Rights: engine.RightsGateway,
		Settings: gateway.Settings(), ReadOnly: true, Input: true,
		Limits: engine.Limits{Processors: 1e9, Memory: 256 << 20, Processes: 64, Log: 1 << 20, Stop: 5 * time.Second},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.goOut(o.Gateway); err != nil {
		t.Fatal(err)
	}
	uplink := ask(t, "", "network", "inspect", "--format", `{{(index .Containers "`+o.Gateway+`").IPv4Address}}`, g.uplink.ID)
	own, err := netip.ParsePrefix(uplink)
	if err != nil {
		t.Fatal(err)
	}
	o.outside = own.Addr()
	o.policy = gateway.Policy{Version: gateway.PolicyVersion, Job: o.Range, Uplink: g.uplink.Range, Reach: reach}
	line, err := o.policy.Encode()
	if err == nil {
		err = g.engine.Input(t.Context(), o.Gateway, string(line))
	}
	if err != nil {
		t.Fatal(err)
	}
	said := exec.CommandContext(t.Context(), "docker", "logs", "--follow", o.Gateway)
	words, err := said.StdoutPipe()
	if err == nil {
		err = said.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = said.Process.Kill() //nolint:errcheck // its first word is all that is asked
		_ = said.Wait()         //nolint:errcheck // it was killed
	}()
	var word protocol.Word
	if err := json.NewDecoder(words).Decode(&word); err != nil || word.Word != protocol.Ready || word.Policy != gateway.PolicyVersion {
		t.Fatalf("the gateway says %+v, %v, and is not ready", word, err)
	}
	return o
}

// goOut gives a gateway the internet of the ground as its way out.
func (g *ground) goOut(gateway string) error {
	_, err := docker("", "run", "--rm", "--network", "container:"+gateway, "--user", "0", "--cap-add", "NET_ADMIN", "--entrypoint", busybox, g.job,
		"ip", "route", "replace", "default", "via", g.way.String())
	return err
}

// renew gives the gateway another reach, as the controller does for a job at its work.
func (o *opened) renew(t *testing.T, reach egress.Reach) error {
	t.Helper()
	o.policy.Reach = reach
	renewed, err := maker.Maker{Engine: o.engine}.Renew(t.Context(), o.instance, o.runner, o.uplink, reach)
	if err == nil && !renewed {
		err = errors.New("no gateway of " + o.runner + " runs")
	}
	return err
}

// try sends attempts from a container and gives what came of each.
func try(t *testing.T, from string, attempts ...wire.Attempt) []string {
	t.Helper()
	text, err := json.Marshal(attempts)
	if err != nil {
		t.Fatal(err)
	}
	var came []string
	if err := json.Unmarshal([]byte(ask(t, string(text), "exec", "--interactive", from, probes, "try")), &came); err != nil || len(came) != len(attempts) {
		t.Fatalf("of %d attempts it told %d: %v", len(attempts), len(came), err)
	}
	return came
}

// heard gives what has arrived at a container since it was asked last.
func heard(t *testing.T, at string) []wire.Packet {
	t.Helper()
	var all []wire.Packet
	if err := json.Unmarshal([]byte(ask(t, "", "exec", at, probes, "heard")), &all); err != nil {
		t.Fatal(err)
	}
	return all
}

func to(proto, address string, port uint16) wire.Attempt {
	return wire.Attempt{Proto: proto, To: netip.AddrPortFrom(netip.MustParseAddr(address), port)}
}

// machine is the address of this machine on the uplink, from which it says things of its own.
func (g *ground) machine() netip.Addr { return g.uplink.Range.Masked().Addr().Next() }

func arrived(at []wire.Packet, address netip.Addr) bool {
	return slices.ContainsFunc(at, func(one wire.Packet) bool { return one.To == address })
}
