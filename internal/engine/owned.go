// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"
)

// What Owner.Labels writes. It never writes io.runpool.managed: a controller that chooses
// by that label would take the object for one of its own.
const (
	labelInstance = "io.runpool.instance"
	labelPart     = "io.runpool.part"
	labelRunner   = "io.runpool.runner"
)

// ObjectKind is which of the things of an engine an object is.
type ObjectKind string

const (
	KindContainer ObjectKind = "container"
	KindNetwork   ObjectKind = "network"
	KindVolume    ObjectKind = "volume"
)

// Part is what an object of an instance is for. The values are in the labels of
// what is there already, so none of them changes.
type Part string

const (
	PartCapsule Part = "capsule"
	PartGateway Part = "gateway"
	PartNetwork Part = "network" // the closed one of a job
	PartUplink  Part = "uplink"
	PartWork    Part = "work"  // the volume that goes with a container
	PartCache   Part = "cache" // a volume that outlives the jobs of its repository
	PartProof   Part = "proof" // a container that tries what the machine promises
)

// Kind is the one kind of object that a part is of. It is empty for no part, and for one
// that is not known, of which there may be any.
func (p Part) Kind() ObjectKind {
	switch p {
	case PartCapsule, PartGateway, PartProof:
		return KindContainer
	case PartNetwork, PartUplink:
		return KindNetwork
	case PartWork, PartCache:
		return KindVolume
	}
	return ""
}

// Owner is whose an object is. It is what proves that one may be removed, and a
// name never does.
type Owner struct {
	Instance string
	Part     Part
	Runner   string // empty when it is of no runner alone
}

// Labels are the ones that say an owner. A field that is empty has none.
func (o Owner) Labels() map[string]string {
	labels := map[string]string{}
	for key, value := range map[string]string{labelInstance: o.Instance, labelPart: string(o.Part), labelRunner: o.Runner} {
		if value != "" {
			labels[key] = value
		}
	}
	return labels
}

// OwnerOf reads an owner from the labels of an object. One that was
// made before there were parts has an instance alone.
func OwnerOf(labels map[string]string) Owner {
	return Owner{Instance: labels[labelInstance], Part: Part(labels[labelPart]), Runner: labels[labelRunner]}
}

// AnyInstance asks Owned for what is of every instance, and no instance has it
// for its name.
const AnyInstance = "*"

// OneInstance tells the name of an instance from what names none. What is marked
// with no other is of nobody, and no instance removes it.
func OneInstance(name string) bool { return name != "" && name != AnyInstance }

// Object is a container, a network or a volume that has an owner.
type Object struct {
	Kind     ObjectKind
	ID, Name string // a volume has its name in both
	Owner    Owner
	Labels   map[string]string // all of them, for whoever tells what has no part
	State    State             // of a container
	Range    netip.Prefix      // of a network that has one alone; one that is being removed may have none left
	Made     time.Time
}

// Made gives what an instance made. What has no more than its label was put there by somebody else, and no
// engine removes it.
func Made(all []Object) []Object {
	return slices.DeleteFunc(slices.Clone(all), func(one Object) bool { return one.Owner.Part == "" })
}

// RemoveAll takes away the containers, then the networks and then the volumes,
// since the first hold the others. One that stays keeps no other, unless it takes
// all the time of the context or the engine is away, and the error names each that did.
func RemoveAll(ctx context.Context, from interface {
	Remove(ctx context.Context, o Object) error
}, all []Object) error {
	order := []ObjectKind{KindContainer, KindNetwork, KindVolume}
	sorted := slices.SortedStableFunc(slices.Values(all), func(a, b Object) int {
		return cmp.Compare(slices.Index(order, a.Kind), slices.Index(order, b.Kind))
	})
	var stay []error
	for _, one := range sorted {
		if err := from.Remove(ctx, one); err != nil {
			stay = append(stay, fmt.Errorf("remove the %s %s: %w", one.Kind, one.Name, err))
			if errors.Is(err, ErrUnavailable) { // as the next ones would give
				break
			}
		}
	}
	return errors.Join(stay...)
}
