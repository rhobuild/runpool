// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/assignment"
)

// TestThePartsAreExactlyThese: the values are on what is there already, and a
// controller finds by them, among the objects of one kind, what the one before it made.
func TestThePartsAreExactlyThese(t *testing.T) {
	kinds := map[Part]ObjectKind{
		PartCapsule: KindContainer, PartGateway: KindContainer, PartProof: KindContainer,
		PartNetwork: KindNetwork, PartUplink: KindNetwork, PartWork: KindVolume, PartCache: KindVolume, "": "", "another": "",
	}
	for part, want := range kinds {
		if got := part.Kind(); got != want {
			t.Errorf("the part %q is of the kind %q, want %q", part, got, want)
		}
	}
	for part, want := range map[Part]string{
		PartCapsule: "capsule", PartGateway: "gateway", PartNetwork: "network", PartUplink: "uplink",
		PartWork: "work", PartCache: "cache", PartProof: "proof",
	} {
		owner := Owner{Instance: "1a2b3c4d", Part: part, Runner: "runpool-1a2b3c4d-7"}
		labels := owner.Labels()
		if !maps.Equal(labels, map[string]string{
			"io.runpool.instance": "1a2b3c4d", "io.runpool.part": want, "io.runpool.runner": "runpool-1a2b3c4d-7",
		}) {
			t.Errorf("%s is written as %v", want, labels)
		}
		if got := OwnerOf(labels); got != owner {
			t.Errorf("%v is read back as %+v", labels, got)
		}
	}
	if got := (Owner{Instance: "1a2b3c4d", Part: PartUplink}).Labels(); len(got) != 2 {
		t.Errorf("what is of no runner is written as %v", got)
	}
	if got := OwnerOf(map[string]string{"com.example.part": "capsule"}); got != (Owner{}) {
		t.Errorf("what is of somebody else is read as %+v", got)
	}
}

// TestNeitherVersionTakesWhatTheOtherMade: both may stand on one machine, and
// each removes what its own labels select.
func TestNeitherVersionTakesWhatTheOtherMade(t *testing.T) {
	const instance = "0123456789abcdef0123456789abcdef"
	labels := Owner{Instance: instance, Part: PartCapsule, Runner: "one"}.Labels()
	if _, ok := OwnershipFrom(labels); ok {
		t.Errorf("version 1 takes %v for its own", labels)
	}
	for key, value := range ManagedBy(assignment.InstanceID(instance)) {
		if key != labelInstance && labels[key] == value {
			t.Errorf("version 1 sweeps by %s, and version 2 writes it", key)
		}
	}
	first := OwnerOf(Ownership{Instance: instance, Lease: "one", Kind: KindContainer, Role: RoleCapsule}.Labels())
	if first != (Owner{Instance: instance}) {
		t.Errorf("what version 1 made is read as %+v; want an instance with no part", first)
	}
}

// keeper removes all but what it is told to keep.
type keeper struct {
	keeps map[string]error
	asked []string
}

func (k *keeper) Remove(_ context.Context, o Object) error {
	k.asked = append(k.asked, o.Name)
	return k.keeps[o.Name]
}

func TestRemovalTellsWhatStays(t *testing.T) {
	all := []Object{
		{Kind: KindVolume, Name: "volume"}, {Kind: KindNetwork, Name: "network"}, {Kind: KindContainer, Name: "capsule"},
		{Kind: KindVolume, Name: "another-volume"}, {Kind: KindContainer, Name: "gateway"},
	}
	given := slices.Clone(all)
	order := []string{"capsule", "gateway", "network", "volume", "another-volume"}

	good := &keeper{}
	if err := RemoveAll(t.Context(), good, all); err != nil || !slices.Equal(good.asked, order) {
		t.Errorf("it asked for %q, %v; want %q", good.asked, err, order)
	}
	for at := range all {
		if all[at].Name != given[at].Name {
			t.Fatalf("the list that was given is now %+v", all)
		}
	}

	busy := errors.New("it is in use")
	bad := &keeper{keeps: map[string]error{"capsule": ErrUnavailable, "network": busy}}
	err := RemoveAll(t.Context(), bad, all)
	if !slices.Equal(bad.asked, order) {
		t.Errorf("it asked for %q; want %q, whatever stays", bad.asked, order)
	}
	if !errors.Is(err, ErrUnavailable) || !errors.Is(err, busy) {
		t.Fatalf("it told %v; want both reasons", err)
	}
	for _, want := range []string{"the container capsule", "the network network"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("it told %v; want %q in it", err, want)
		}
	}
}
