// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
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
	Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error)
	Remove(ctx context.Context, o engine.Object) error
}

// OpenState gives the store of a folder to the one controller of its instance on this
// machine, which it is until it closes the store. So that comes once nothing of it asks
// the engine any more. When the disk has no room for the store, what earlier runners left
// on the machine and does not run is removed first.
func OpenState(ctx context.Context, dir string, e Engine, log *slog.Logger) (*state.Store, error) {
	return start{engine: e, log: log, take: take, open: state.OpenOn}.state(ctx, dir)
}

// ErrOtherInstance is of a command that names one instance on the folder of another.
var ErrOtherInstance = errors.New("this state is of another instance than the one that the command names")

// TakeState gives the store of a folder to a command that works in the place of the
// controller of an instance, as an uninstall does. It has all that OpenState has, so no
// controller of the instance starts on this machine until the command closes the store,
// which comes once it asks the engine for nothing more. It makes no store and moves none,
// and leaves that of another instance as it was. On a full disk it is refused, and nothing
// is removed: what a controller would remove there says how a runner ended, and the command
// has not asked yet whether it may go on.
func TakeState(ctx context.Context, dir, instance string, e Engine) (*state.Store, error) {
	only := func(ctx context.Context, found string) (io.Closer, error) {
		if found != instance {
			return nil, fmt.Errorf("%w (it is of %q, and the command names %q)", ErrOtherInstance, found, instance)
		}
		return take(ctx, found)
	}
	return start{engine: e, take: only, open: state.OpenExisting}.state(ctx, dir)
}

// Sweep is that of Parts, for such a command.
func Sweep(ctx context.Context, e engine.Engine) error {
	return Parts{Engine: e, Take: take}.Sweep(ctx)
}

// start is what a controller begins with, or a command in its place, and the
// state.Machine of its store. The two functions are those of the machine.
type start struct {
	engine Engine
	log    *slog.Logger // of what Free removes, which is of a controller alone
	take   func(ctx context.Context, instance string) (io.Closer, error)
	open   func(ctx context.Context, dir string, on state.Machine) (*state.Store, error)
}

func (s start) state(ctx context.Context, dir string) (*state.Store, error) {
	if err := s.onMachine(ctx); err != nil {
		return nil, err
	}
	return s.open(ctx, dir, s)
}

func (s start) onMachine(ctx context.Context) error {
	ctx, enough := context.WithTimeout(ctx, answers)
	defer enough()
	_, err := onMachine(ctx, s.engine)
	return err
}

// onMachine finds the container of this program, and refuses one that has a network of its own. There
// each one gets the name of the instance, and none would hear of another.
func onMachine(ctx context.Context, e Engine) (engine.Self, error) {
	self, err := e.Self(ctx)
	if err != nil {
		return self, fmt.Errorf("find our own container: %w", err)
	}
	if !self.OnMachine {
		return self, errOwnNetwork
	}
	return self, nil
}

// Claim takes the name of an instance.
func (s start) Claim(ctx context.Context, instance string) (io.Closer, error) {
	if err := Named(instance); err != nil {
		return nil, err
	}
	return s.take(ctx, instance)
}

// Named refuses the instance of a store that says no name of one, which is damaged: to the engine it may
// be the word for every instance, whose containers would be removed.
func Named(instance string) error {
	if !engine.OneInstance(instance) {
		return fmt.Errorf("%w (its instance is %q, which names none)", state.ErrDamaged, instance)
	}
	return nil
}
