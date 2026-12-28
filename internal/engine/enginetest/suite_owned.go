// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

func listsWhatIsOwned(t *testing.T, h Host) {
	old, strange := h.Instance+"-old", h.Instance+"-strange"
	labels := engine.Owner{Instance: h.Instance}.Labels() // and no part
	labels["maintainer"] = "somebody"
	h.Place(engine.KindVolume, old, labels)
	h.Place(engine.KindVolume, strange, map[string]string{"maintainer": "somebody"})
	h.start(t, h.proof("waiter", "waits"))
	for _, instance := range []string{h.Instance, engine.AnyInstance} {
		volumes := h.owned(t, instance, engine.KindVolume)
		found := slices.IndexFunc(volumes, func(o engine.Object) bool { return o.Name == old })
		if found < 0 {
			t.Fatalf("of the instance %q the one with no part is not in %+v", instance, volumes)
		}
		if !maps.Equal(volumes[found].Labels, labels) {
			t.Errorf("of its labels %v it tells %v", labels, volumes[found].Labels)
		}
		clear(volumes[found].Labels) // an answer is of whoever asked
		if slices.ContainsFunc(volumes, func(o engine.Object) bool { return o.Name == strange }) {
			t.Errorf("of the instance %q there is a volume that nobody marked", instance)
		}
		if err := h.Engine.Remove(t.Context(), volumes[found]); !errors.Is(err, engine.ErrForeignResource) {
			t.Errorf("to remove what has no part gave %v", err)
		}
		if all := h.owned(t, instance, engine.KindContainer); !slices.ContainsFunc(all, func(o engine.Object) bool {
			return o.Name == h.Instance+"-waiter" && o.Owner.Part == engine.PartProof && o.State.Running && !o.Made.IsZero()
		}) {
			t.Errorf("of the instance %q the container is not in %+v", instance, all)
		}
	}
	if all := h.owned(t, h.Instance+"-other", engine.KindContainer); len(all) > 0 {
		t.Errorf("another instance has %+v", all)
	}
	if all, err := h.Engine.Owned(t.Context(), engine.Owner{}); err == nil {
		t.Errorf("nobody said whose he asks, and was given %+v", all)
	}
}

// listsWhatAnOwnerHas holds that each field of an owner chooses, and one that is empty does not.
func listsWhatAnOwnerHas(t *testing.T, h Host) {
	uplink, err := h.Engine.Uplink(t.Context(), h.Instance)
	if err != nil {
		t.Fatal(err)
	}
	for _, runner := range []string{"first", "second"} {
		if _, err := h.Engine.OpenJobNetwork(t.Context(), uplink, h.gateway(runner)); err != nil {
			t.Fatal(err)
		}
	}
	h.Place(engine.KindNetwork, h.Instance+"-old", engine.Owner{Instance: h.Instance, Runner: "first"}.Labels())
	for of, want := range map[engine.Owner][]string{
		{Instance: h.Instance, Runner: "first"}:                               {" of first", "gateway of first", "network of first"},
		{Instance: h.Instance, Part: engine.PartGateway}:                      {"gateway of first", "gateway of second"},
		{Instance: h.Instance, Part: engine.PartGateway, Runner: "second"}:    {"gateway of second"},
		{Instance: h.Instance, Part: engine.PartNetwork, Runner: "first"}:     {"network of first"},
		{Instance: h.Instance, Part: engine.PartUplink}:                       {"uplink of "},
		{Instance: h.Instance, Part: engine.PartWork}:                         nil,
		{Instance: h.Instance + "-other", Runner: "first"}:                    nil,
		{Instance: h.Instance, Part: engine.PartGateway, Runner: "the third"}: nil,
	} {
		all, err := h.Engine.Owned(t.Context(), of)
		if err != nil {
			t.Error(err)
		}
		var got []string
		for _, one := range all {
			got = append(got, string(one.Owner.Part)+" of "+one.Owner.Runner)
		}
		if slices.Sort(got); !slices.Equal(got, want) {
			t.Errorf("of %+v it lists %q, want %q", of, got, want)
		}
	}
}
