// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/netip"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/engine"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/gateway"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/witness"
)

func TestEachContainerHasTheFormOfItsPart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDocker()
		life(t, t.Context(), d, nil, func(*Task) {})
		network := Name("one", "network")

		got := d.specs[gatewayName]
		if got.Image != "ours" || got.Network != uplinkName || d.joined[gatewayName] != network {
			t.Errorf("the gateway is of %s, on %s and %s", got.Image, got.Network, d.joined[gatewayName])
		}
		if !slices.Equal(got.Capabilities, []string{"NET_ADMIN"}) || !got.ReadOnly || got.AsRoot || len(got.Volumes) > 0 {
			t.Errorf("the rights of the gateway are %+v", got)
		}
		if got.Settings["net.ipv4.ip_forward"] != "1" || !maps.Equal(got.Settings, gatewaySettings) {
			t.Errorf("the settings of the gateway are %v", got.Settings)
		}

		// A capsule is on the job's network and on no other.
		got = d.specs[capsuleName]
		if got.Image != "image" || got.Network != network || d.joined[capsuleName] != "" {
			t.Errorf("the capsule is of %s, on %s and %s", got.Image, got.Network, d.joined[capsuleName])
		}
		if !got.AsRoot || len(got.Capabilities) > 0 || !maps.Equal(got.Volumes, map[string]string{"/var/lib/docker": "", job.Folder: "lane"}) {
			t.Errorf("the rights of the capsule are %+v", got)
		}
		if !bytes.Contains(d.given, []byte(strings.TrimPrefix(protocol.BinFolder, "/")+"/iptables")) {
			t.Error("the capsule did not get the iptables where its Docker looks")
		}

		// Each starts one program, by its path in the image or in what it is given.
		for name, want := range map[string][]string{
			gatewayName: {"/gateway", "serve", "/runpool-tools"}, capsuleName: {"/runpool/helper", "capsule"},
		} {
			if got := slices.Concat(d.specs[name].Entrypoint, d.specs[name].Arguments); !slices.Equal(got, want) {
				t.Errorf("%s starts %q", name, got)
			}
		}

		for name, spec := range d.specs {
			if spec.Memory <= 0 || spec.Processes <= 0 {
				t.Errorf("%s has no limit: %+v", name, spec)
			}
			// What has no label is not found when the job is removed.
			if spec.Labels[jobLabel] != "one" || d.made[network][jobLabel] != "one" {
				t.Errorf("%s has the labels %v, and the network %v", name, spec.Labels, d.made[network])
			}
		}
	})
}

func TestTheNetworksOfTheMachineAndOfItsEngineAreClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDocker()
		told := ""
		d.input = func(name, line string) {
			if name == gatewayName {
				told = line
			}
		}
		life(t, t.Context(), d, nil, nil)
		policy, err := gateway.DecodePolicy([]byte(told))
		if err != nil {
			t.Fatal(err)
		}
		if policy.Uplink.String() != "51.2.0.0/24" {
			t.Errorf("the uplink is %s", policy.Uplink)
		}
		for _, closed := range []string{"51.5.0.0/24", "51.2.0.0/24", "51.4.0.0/16", "10.0.0.0/8"} {
			if !slices.Contains(policy.Closed, netip.MustParsePrefix(closed)) {
				t.Errorf("%s is open: %v", closed, policy.Closed)
			}
		}
	})
}

func TestWhatCannotBeRemovedIsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDocker()
		d.stuck = errors.New("it is in use")
		events := life(t, t.Context(), d, nil, nil)
		if removed, _ := Find(events, Removed); len(removed.Left) != 2 || removed.Detail != "it is in use" {
			t.Errorf("what is left is %+v", removed)
		}
	})
}

// TestThreePlacesCallTheWitness runs with no time of its own, since the
// witness listens for real.
func TestThreePlacesCallTheWitness(t *testing.T) {
	d := newDocker()
	d.jobTime, d.jobCode = time.Millisecond, 0
	given := make(map[string]string)
	d.input = func(name, line string) { given[name] = line }
	path := filepath.Join(t.TempDir(), JournalName)
	journal, _, err := OpenJournal(path, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = journal.Close() }() // Each line was made sure of.
	c := &Controller{
		task:    Task{Name: "one", Image: "image", Lane: "lane", Watch: true, Patience: 60, Limit: 3600, Plan: job.Plan{Do: job.Steps, Exit: 23}},
		journal: journal, engine: d, own: engine.Container{ID: "self", Image: "ours"}, links: machine, root: ownRoot(t), broken: make(chan error, 1),
	}
	if _, err := c.life(t.Context()); err != nil {
		t.Fatal(err)
	}
	open := Name("one", "open")
	if spec := d.specs[open]; spec.Network != uplinkName || spec.AsRoot || len(spec.Capabilities) > 0 {
		t.Errorf("the open container is %+v", spec)
	} else if got := slices.Concat(spec.Entrypoint, spec.Arguments); !slices.Equal(got, []string{"/gateway", "call"}) {
		t.Errorf("the open container starts %q", got)
	}
	var numbers []witness.Try
	if err := json.Unmarshal([]byte(given[open]), &numbers); err != nil || len(numbers) != len(c.stand.open) || len(numbers) > 0 && !reflect.DeepEqual(numbers, c.stand.open) {
		t.Errorf("the open container was given %v, %v", numbers, err)
	}
	plan, err := job.ReadCredential(given[capsuleName])
	if err != nil || len(plan.Tries) != len(c.stand.job) || len(plan.Tries) > 0 && !reflect.DeepEqual(plan.Tries, c.stand.job) {
		t.Errorf("the job was given %v, %v", plan.Tries, err)
	}
	if err := c.stand.witness.Close(); err != nil {
		t.Error(err)
	}
}

func TestOneFormOfTheJobIsTooMany(t *testing.T) {
	w, err := witness.Listen(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	address := []netip.Addr{netip.MustParseAddr("127.0.0.1")}
	s := &stand{witness: w, own: witness.Plan(address, w.Port()), open: witness.Plan(address, w.Port()), job: witness.Plan(address, w.Port())}
	for _, tries := range [][]witness.Try{s.own, s.open, s.job} {
		w.Expect(tries)
	}
	called := append(append(slices.Clone(s.own), s.open[0]), s.job[0])
	witness.Call(t.Context(), called)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	look := time.NewTicker(time.Millisecond)
	defer look.Stop()
	for len(w.Heard(called)) < len(called) {
		select {
		case <-look.C:
		case <-ctx.Done():
			t.Fatalf("%d of %d numbers arrived", len(w.Heard(called)), len(called))
		}
	}
	path := filepath.Join(t.TempDir(), JournalName)
	journal, _, err := OpenJournal(path, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(s.verdict(journal), journal.Close()); err != nil {
		t.Fatal(err)
	}
	events, err := ReadJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	heard, ok := Find(events, Heard)
	if !ok || !slices.Equal(heard.Tries.Own.Arrived, address) || len(heard.Tries.Open.Arrived) != 0 || !slices.Equal(heard.Tries.Job.Arrived, address) {
		t.Errorf("it heard %+v", heard.Tries)
	}
}
