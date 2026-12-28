// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// object is a container, a network or a volume, of anybody.
type object struct {
	engine.Object
	with      string // the ID of the container that a volume goes with
	container *container
}

// Place makes a network or a volume as somebody else would: another program,
// or a controller that gave its objects no part.
func (e *Engine) Place(kind engine.ObjectKind, name string, labels map[string]string) {
	e.t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	if kind == engine.KindContainer {
		e.t.Fatalf("place the container %q: it has no program", name)
	}
	if _, err := e.put(kind, name, labels); err != nil {
		e.t.Fatal(err)
	}
}

// LoseRange leaves a network listed with no range, as one that the engine is taking away.
func (e *Engine) LoseRange(id string) {
	e.t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	losing := e.find(engine.KindNetwork, id)
	if losing == nil {
		e.t.Fatalf("take the range of the network %q: there is none", id)
	}
	losing.Range = netip.Prefix{}
}

// Left lists all that there is, of anybody, in the order in which it was made.
func (e *Engine) Left() []engine.Object {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.list(func(*object) bool { return true })
}

func (e *Engine) list(wanted func(*object) bool) (all []engine.Object) {
	for _, o := range e.objects {
		if wanted(o) {
			seen := o.Object
			seen.Labels = maps.Clone(o.Labels)
			if o.container != nil {
				seen.State = o.container.state
			}
			all = append(all, seen)
		}
	}
	return all
}

func (e *Engine) find(kind engine.ObjectKind, id string) *object {
	for _, o := range e.objects {
		if o.Kind == kind && o.ID == id {
			return o
		}
	}
	return nil
}

func (e *Engine) put(kind engine.ObjectKind, name string, labels map[string]string) (*object, error) {
	made := &object{Object: engine.Object{Kind: kind, ID: e.next(), Name: name, Owner: engine.OwnerOf(labels), Labels: maps.Clone(labels), Made: time.Now()}}
	if kind == engine.KindVolume {
		made.ID = name // it has no other
	}
	for _, o := range e.objects {
		if o.Kind == kind && o.Name == name {
			return nil, fmt.Errorf("make the %s %q: %w", kind, name, engine.ErrAlreadyExists)
		}
	}
	if kind == engine.KindNetwork {
		made.Range = e.span()
		defer e.tell()
	}
	e.objects = append(e.objects, made)
	return made, nil
}

// drop takes away what one object is, and what went with it.
func (e *Engine) drop(gone *object) {
	if gone.container != nil {
		gone.container.end(killed)
	}
	if gone.Kind == engine.KindNetwork {
		defer e.tell()
	}
	e.objects = slices.DeleteFunc(e.objects, func(o *object) bool { return o == gone || o.with == gone.ID })
}

// user is a container that keeps an object from being removed.
func (e *Engine) user(of *object) *container {
	for _, o := range e.objects {
		c := o.container
		if c == nil {
			continue
		}
		switch of.Kind {
		case engine.KindNetwork: // one that does not run is on no network
			if c.state.Running && slices.Contains(c.on, of.ID) {
				return c
			}
		case engine.KindVolume:
			if of.with == o.ID || slices.Contains(slices.Collect(maps.Values(c.spec.Volumes)), of.Name) {
				return c
			}
		case engine.KindContainer:
		}
	}
	return nil
}

func (e *Engine) MakeVolume(ctx context.Context, name string, o engine.Owner) error {
	_, err := ask(ctx, e, MakeVolume, func(context.Context) (none, error) {
		if name == "" || !engine.OneInstance(o.Instance) || o.Part.Kind() != engine.KindVolume {
			return none{}, fmt.Errorf("make the volume %q for %+v: it needs a name, an instance and a part of volumes", name, o)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		found := e.find(engine.KindVolume, name)
		if found == nil {
			_, err := e.put(engine.KindVolume, name, o.Labels())
			return none{}, err
		}
		if found.Owner != o {
			return none{}, fmt.Errorf("make the volume %q: %w", name, engine.ErrForeignResource)
		}
		return none{}, nil
	})
	return err
}

func (e *Engine) Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error) {
	return ask(ctx, e, Owned, func(context.Context) ([]engine.Object, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		if of.Instance == "" {
			return nil, errors.New("list what an instance has: nobody said which")
		}
		return e.list(func(o *object) bool {
			return o.Owner.Instance != "" && (of.Instance == engine.AnyInstance || o.Owner.Instance == of.Instance) &&
				(of.Part == "" || o.Owner.Part == of.Part) && (of.Runner == "" || o.Owner.Runner == of.Runner)
		}), nil
	})
}

func (e *Engine) Remove(ctx context.Context, o engine.Object) error {
	_, err := ask(ctx, e, Remove, func(context.Context) (none, error) {
		if o.Owner.Part == "" {
			return none{}, fmt.Errorf("remove the %s %q, which has no part: %w", o.Kind, o.Name, engine.ErrForeignResource)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		found := e.find(o.Kind, o.ID)
		if found == nil {
			return none{}, nil
		}
		if found.Owner != o.Owner {
			return none{}, fmt.Errorf("remove the %s %q: %w", o.Kind, o.Name, engine.ErrForeignResource)
		}
		if c := e.user(found); c != nil {
			return none{}, fmt.Errorf("remove the %s %q, which the container %q uses", o.Kind, o.Name, c.spec.Name)
		}
		e.drop(found)
		return none{}, nil
	})
	return err
}
