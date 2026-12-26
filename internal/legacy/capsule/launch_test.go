// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/assignment"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/legacy/capsule/protocol"
	"github.com/rhobuild/runpool/v2/internal/legacy/config"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// bootingDaemon makes whatever it is asked for, and its containers say what a
// test gives them to say.
type bootingDaemon struct {
	made []engine.ContainerSpec
	// version, gateway and capsule are what is read in the containers. Empty is
	// a file that is not there yet.
	version, gateway, capsule string
	// refuses is what the capsule answers to its credential.
	refuses string
	given   []string
}

func (d *bootingDaemon) CreateNetwork(context.Context, engine.NetworkSpec) (string, error) {
	return "network", nil
}

func (d *bootingDaemon) CreateVolume(_ context.Context, name string, _ map[string]string) (string, error) {
	return name, nil
}

func (d *bootingDaemon) CreateContainer(_ context.Context, spec engine.ContainerSpec) (string, error) {
	d.made = append(d.made, spec)
	return spec.Name, nil
}

func (d *bootingDaemon) StartContainer(context.Context, string) error         { return nil }
func (d *bootingDaemon) ConnectNetwork(context.Context, string, string) error { return nil }
func (d *bootingDaemon) NetworkSubnet(context.Context, string) (string, error) {
	return "172.20.0.0/24", nil
}

func (d *bootingDaemon) ContainerIPOn(context.Context, string, string) (ip, subnet string, err error) {
	return "172.20.0.2", "172.20.0.0/24", nil
}

func (d *bootingDaemon) ContainerStatus(context.Context, string) (engine.ContainerState, error) {
	return engine.ContainerState{Status: engine.StatusRunning}, nil
}

func (d *bootingDaemon) Exec(_ context.Context, id string, cmd []string) (int, string, error) {
	said := d.capsule
	switch {
	case cmd[0] == "cat":
		said = d.version
	case strings.Contains(id, string(engine.RoleGateway)):
		said = d.gateway
	}
	if said == "" {
		return 1, "no such file", nil
	}
	return 0, said, nil
}

func (d *bootingDaemon) ExecWithInput(_ context.Context, _ string, _ []string, input []byte) (int, string, error) {
	d.given = append(d.given, string(input))
	if d.refuses != "" {
		return 1, d.refuses, nil
	}
	return 0, "", nil
}

func (d *bootingDaemon) OwnedIDByName(context.Context, engine.ObjectKind, string, assignment.InstanceID, assignment.LeaseID) (string, error) {
	return "", nil
}

func (d *bootingDaemon) TailLogs(context.Context, string, int) (string, error) { return "", nil }

const theCredential = "the-credential-of-one-runner"

// prepared launches a capsule whose jobs reach the network through a gateway.
func (d *bootingDaemon) prepared(ctx context.Context) error {
	_, err := NewLauncher(d, "gateway-image").Prepare(ctx, Spec{
		LeaseID: "lease-0123456789ab", InstanceID: "instance", CapsuleImage: "capsule-image", JITConfig: secret.Hide(theCredential),
		Resources: config.Resources{Memory: 2 << 30, CPU: 2e9, PIDs: 512}, CgroupDriver: "systemd",
		Sandbox: &Sandbox{UplinkNetworkID: "uplink", UplinkSubnet: "172.21.0.0/24", Deny: []string{"10.0.0.0/8"}},
	}, &recorder{})
	return err
}

func booted() *bootingDaemon {
	return &bootingDaemon{version: protocol.Version, gateway: string(protocol.StateReady), capsule: string(protocol.StateWaiting)}
}

// TestACapsuleIsMadeBehindItsGateway: the gateway is there before the capsule is,
// and the capsule is given its address.
func TestACapsuleIsMadeBehindItsGateway(t *testing.T) {
	d := booted()
	if err := d.prepared(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(d.made) != 2 || d.made[0].Image != "gateway-image" || d.made[1].Image != "capsule-image" {
		t.Fatalf("the containers are %+v; want the gateway and then the capsule", d.made)
	}
	if env := strings.Join(d.made[1].Env, " "); !strings.Contains(env, "HTTPS_PROXY=http://172.20.0.2:") {
		t.Errorf("the capsule is told %q; want the address of its gateway", env)
	}
	if len(d.given) != 1 || d.given[0] != theCredential {
		t.Errorf("the capsule was given %q", d.given)
	}
}

// TestARefusedCredentialIsNotInTheError, because an error goes to the log.
func TestARefusedCredentialIsNotInTheError(t *testing.T) {
	d := booted()
	d.refuses = "there is no room"
	err := d.prepared(t.Context())
	if err == nil || !strings.Contains(err.Error(), d.refuses) {
		t.Fatalf("got %v; want what the capsule said", err)
	}
	if strings.Contains(err.Error(), theCredential) {
		t.Errorf("the error holds the credential: %v", err)
	}
}

// TestAContainerThatNeverSaysThatItIsReadyIsGivenUp. One that runs and says
// nothing would keep the place of the job for as long as it is waited for.
func TestAContainerThatNeverSaysThatItIsReadyIsGivenUp(t *testing.T) {
	for _, test := range []struct {
		name   string
		limit  time.Duration
		silent func(*bootingDaemon)
	}{
		{"what it speaks", protocolTimeout, func(d *bootingDaemon) { d.version = "" }},
		{"the state of the gateway", readyTimeout, func(d *bootingDaemon) { d.gateway = "" }},
		{"the state of the capsule", readyTimeout, func(d *bootingDaemon) { d.capsule = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, start := booted(), time.Now()
				test.silent(d)
				ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
				defer cancel()
				if err := d.prepared(ctx); err == nil {
					t.Error("a capsule that is not ready is no error")
				}
				if took := time.Since(start); took < test.limit || took > test.limit+2*readyPollInterval {
					t.Errorf("it was given up after %s; want %s", took, test.limit)
				}
			})
		})
	}
}
