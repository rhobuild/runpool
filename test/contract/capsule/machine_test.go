// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule_test

import (
	"context"
	"runtime"
	"testing"
	"time"

	maker "github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/isolation"
)

// ways gives the internet of the ground to all of a check that is on the uplink: to its gateways, as
// a detour does, and to the probe that is of no runner.
type ways struct {
	detour
	free *string // the ID of that probe
}

func (w ways) Create(ctx context.Context, c engine.Container) (string, error) {
	id, err := w.detour.Create(ctx, c)
	if c.Owner.Runner == "" {
		*w.free = id
	}
	return id, err
}

func (w ways) Start(ctx context.Context, id string) error {
	if err := w.detour.Start(ctx, id); err != nil || id != *w.free {
		return err
	}
	return w.ground.goOut(id)
}

// A machine with this Docker keeps a job in, and it hears a container that nothing keeps in. So the
// check of each part asks the kernel for what it has, and not for what this program supposes. Once
// its runner is removed nothing of the check is there.
func TestThisMachineKeepsAJobIn(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	m := maker.Maker{Engine: ways{detour{g.engine, g}, new(string)}, Image: g.image, Architecture: runtime.GOARCH}
	job := maker.Job{Instance: g.instance, Runner: "checks", Wall: engine.WallNone, Uplink: g.uplink, Reach: g.reach(t)}
	ctx, enough := context.WithTimeout(t.Context(), 5*time.Minute)
	defer enough()
	began := time.Now()
	got, err := isolation.New(m).Machine(ctx, isolation.Asked{Job: job, Outside: open + ":443"})
	t.Logf("it took %s", time.Since(began))
	if err != nil || len(got.Failures)+len(got.Unheard) > 0 {
		t.Errorf("the check gives %+v, %v", got, err)
	}
	if err := m.Remove(t.Context(), g.instance, job.Runner); err != nil {
		t.Error(err)
	}
	left, err := g.engine.Owned(t.Context(), engine.Owner{Instance: g.instance})
	if err != nil || len(left) != 1 || left[0].ID != g.uplink.ID {
		t.Errorf("beside the uplink there is still %+v, %v", left, err)
	}
}
