// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"cmp"
	"context"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// clears is how long the engine has to remove what jobs wrote, which here is what fills a
// disk. What it did not end by then, the next start finds.
const clears = 5 * time.Minute

// Free removes the runners of an instance that do not run, with all that they have on the
// machine. It says each one in the log, since nothing else will say how it ended: the
// store is closed. What it could not do is said there too.
//
// They are removed at the same time, so one that does not leave keeps no other, and the
// start does not wait for each in its turn.
func (s start) Free(ctx context.Context, instance string) {
	asked, enough := context.WithTimeout(ctx, answers)
	defer enough()
	all, err := s.engine.Owned(asked, engine.Owner{Instance: instance})
	if err != nil {
		s.log.Warn("the disk has no room for the state, and the engine does not say all that this instance has", "error", err)
	}
	ctx, over := context.WithTimeout(ctx, clears)
	defer over()
	var each sync.WaitGroup
	for runner, one := range remains(all) {
		each.Go(func() { s.clear(ctx, runner, one, err == nil) })
	}
	each.Wait()
}

// clear removes what there is of one runner. Whole says that the engine left nothing out:
// a runner whose capsule it could not read may be at work, and its gateway shows nothing.
func (s start) clear(ctx context.Context, runner string, one *remain, whole bool) {
	log := s.log.With("runner", runner)
	switch {
	case one.runs:
		log.Warn("the disk has no room for the state, and this runner still runs, so it stays")
		return
	case one.capsule == nil && !whole:
		log.Warn("the disk has no room for the state, and nobody knows whether this runner still runs, so it stays")
		return
	case one.capsule != nil && !one.capsule.Started.IsZero():
		log = log.With("exitCode", one.capsule.Code, "endedAt", one.capsule.Ended)
	}
	if err := engine.RemoveAll(ctx, s.engine, one.objects); err != nil {
		log.Warn("the disk has no room for the state, and not all of this runner could be removed", "error", err)
		return
	}
	log.Warn("removed what this runner left, since the disk has no room for the state: how it ended is told here alone")
}

// remain is what the machine has of one runner.
type remain struct {
	objects []engine.Object
	capsule *engine.State // nil when there is none
	runs    bool          // one of its containers does, and not only its gateway, which goes on when the job is over
}

// remains sorts what an instance has by its runners. What is of none is of the instance
// itself, as its uplink and the volumes of its caches are. A volume that outlives the jobs
// is kept also if it names a runner.
func remains(all []engine.Object) map[string]*remain {
	by := map[string]*remain{}
	for _, o := range all {
		if o.Owner.Runner == "" || o.Owner.Part == engine.PartCache {
			continue
		}
		one := cmp.Or(by[o.Owner.Runner], &remain{})
		by[o.Owner.Runner] = one
		one.objects = append(one.objects, o)
		if o.Owner.Part == engine.PartCapsule {
			one.capsule = &o.State
		}
		if o.Kind == engine.KindContainer && o.Owner.Part != engine.PartGateway {
			one.runs = one.runs || o.State.Running
		}
	}
	return by
}
