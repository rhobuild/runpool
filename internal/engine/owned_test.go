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
)

// TestThePartsAreExactlyThese: the values are on what is there already, and a
// controller finds by them, among the objects of one kind, what the one before it made.
func TestThePartsAreExactlyThese(t *testing.T) {
	for part, kind := range map[string]ObjectKind{
		"capsule": KindContainer, "gateway": KindContainer, "proof": KindContainer,
		"network": KindNetwork, "uplink": KindNetwork, "work": KindVolume, "cache": KindVolume, "another": "",
	} {
		if got := Part(part).Kind(); got != kind {
			t.Errorf("the part %q is of the kind %q, want %q", part, got, kind)
		}
	}
	owner := Owner{Instance: "1a2b3c4d", Part: PartCapsule, Runner: "runpool-1a2b3c4d-7"}
	labels := owner.Labels()
	if !maps.Equal(labels, map[string]string{
		"io.runpool.instance": "1a2b3c4d", "io.runpool.part": "capsule", "io.runpool.runner": "runpool-1a2b3c4d-7",
	}) || OwnerOf(labels) != owner {
		t.Errorf("%+v is written as %v, and read back as %+v", owner, labels, OwnerOf(labels))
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

// TestRemovalTellsWhatStays: a container goes before what it holds, and one that stays
// keeps no other. An engine that is away is not asked for the rest.
func TestRemovalTellsWhatStays(t *testing.T) {
	stuck, busy := errors.New("it does not end"), errors.New("it is in use")
	k := &keeper{keeps: map[string]error{"capsule": stuck, "network": busy, "volume": ErrUnavailable}}
	err := RemoveAll(t.Context(), k, []Object{
		{Kind: KindVolume, Name: "volume"}, {Kind: KindNetwork, Name: "network"}, {Kind: KindContainer, Name: "capsule"}, {Kind: KindVolume, Name: "volume 2"},
	})
	if want := []string{"capsule", "network", "volume"}; !slices.Equal(k.asked, want) {
		t.Errorf("it asked for %q; want %q", k.asked, want)
	}
	if !errors.Is(err, stuck) || !errors.Is(err, busy) || !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "the network network") {
		t.Errorf("it told %v; want each reason and their names", err)
	}
}
