// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// answers is how long the engine has for a question of the start.
const answers = 30 * time.Second

// Engine is what the start asks of the engine.
type Engine interface {
	Self(ctx context.Context) (engine.Self, error)
	Owned(ctx context.Context, instance string) ([]engine.Object, error)
	Remove(ctx context.Context, o engine.Object) error
}

// OpenState gives the store of a folder to the one controller of its instance on this
// machine, which it is until it closes the store. So that comes once nothing of it asks
// the engine any more. When the disk has no room for the store, what earlier runners left
// on the machine and does not run is removed first.
func OpenState(ctx context.Context, dir string, e Engine, log *slog.Logger) (*state.Store, error) {
	return start{engine: e, log: log, take: take, open: state.OpenOn}.state(ctx, dir)
}

// start is what a controller begins with, and the state.Machine of its store. The two
// functions are those of the machine.
type start struct {
	engine Engine
	log    *slog.Logger
	take   func(ctx context.Context, instance string) (io.Closer, error)
	open   func(ctx context.Context, dir string, on state.Machine) (*state.Store, error)
}

func (s start) state(ctx context.Context, dir string) (*state.Store, error) {
	if err := s.onMachine(ctx); err != nil {
		return nil, err
	}
	return s.open(ctx, dir, s)
}

// onMachine refuses a controller that has a network of its own. There each one gets the
// name of the instance, and none would hear of another.
func (s start) onMachine(ctx context.Context) error {
	ctx, enough := context.WithTimeout(ctx, answers)
	defer enough()
	self, err := s.engine.Self(ctx)
	if err != nil {
		return fmt.Errorf("find our own container: %w", err)
	}
	if !self.OnMachine {
		return errOwnNetwork
	}
	return nil
}

// Claim takes the name of an instance. A store that says no name of one is damaged: to
// the engine it may be the word for every instance, whose containers would be removed.
func (s start) Claim(ctx context.Context, instance string) (io.Closer, error) {
	if !engine.OneInstance(instance) {
		return nil, fmt.Errorf("%w (its instance is %q, which names none)", state.ErrDamaged, instance)
	}
	return s.take(ctx, instance)
}
