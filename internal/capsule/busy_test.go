// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"cmp"
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// takes is a capsule whose runner takes a job after a while, which ends after another one.
func takes(after, lasts time.Duration) enginetest.Program {
	return func(ctx context.Context, p enginetest.Process) int {
		said := protocol.Say(p.Out, protocol.Word{Word: protocol.Ready})
		select {
		case <-time.After(after):
		case <-ctx.Done():
		}
		for ends := time.Now().Add(lasts); time.Now().Before(ends) && ctx.Err() == nil && said == nil; {
			said = protocol.Say(p.Out, protocol.Word{Word: protocol.Busy})
			select {
			case <-time.After(time.Minute):
			case <-ctx.Done():
			}
		}
		return 0
	}
}

// fails is a capsule that says after a while why it will never be ready, and ends.
func fails(ctx context.Context, p enginetest.Process) int {
	if pause(ctx, 4*time.Minute) != nil || protocol.Say(p.Out, protocol.Word{Word: protocol.Failed, Why: "a reason"}) != nil {
		return 1
	}
	pause(ctx, time.Second) //nolint:errcheck // it ends in any case
	return protocol.NoRunner
}

// drowsy is an engine that gives the first line of a log just before nobody waits for it any more, and each
// of the others a while after the one before.
type drowsy struct{ Engine }

func (e drowsy) Output(ctx context.Context, id string, since time.Time, b engine.Bound, each func(line []byte)) (int64, error) {
	after := Silence - time.Second
	return e.Engine.Output(ctx, id, since, b, func(line []byte) {
		if pause(ctx, after) == nil {
			each(line)
		}
		after = 10 * time.Second
	})
}

// TestWhoeverIsNotHeardMayHaveAJob: an uninstall would end a job that it takes for none.
func TestWhoeverIsNotHeardMayHaveAJob(t *testing.T) {
	const long = 24 * time.Hour
	for name, tc := range map[string]struct {
		inside        enginetest.Program
		breaks        func(t *testing.T, s *stage)
		busy, unknown bool
		silence       time.Duration // or Silence
	}{
		"it has one":                                     {inside: takes(0, long), busy: true},
		"it takes one meanwhile":                         {inside: takes(4*time.Minute, long), busy: true},
		"it has none":                                    {inside: takes(long, 0)},
		"it ends meanwhile":                              {inside: takes(4*time.Minute, 0)},
		"it fails meanwhile":                             {inside: fails},
		"it is taken away meanwhile":                     {inside: takes(long, 0), breaks: func(t *testing.T, s *stage) { time.AfterFunc(time.Minute, func() { s.clean(t) }) }},
		"it is not ready":                                {inside: waits, unknown: true},
		"the engine gives nothing of what it says":       {inside: takes(long, 0), breaks: func(t *testing.T, s *stage) { s.Break(enginetest.Output, enginetest.Never()) }, unknown: true},
		"the engine is lost and comes back":              {inside: takes(long, 0), breaks: func(t *testing.T, s *stage) { go away(s, time.Second, time.Second) }, unknown: true},
		"the engine is late with what it says":           {inside: takes(0, long), breaks: func(_ *testing.T, s *stage) { s.maker.Engine = drowsy{s.maker.Engine} }, busy: true},
		"the engine is late with it for a short silence": {inside: takes(0, long), breaks: func(_ *testing.T, s *stage) { s.maker.Engine = drowsy{s.maker.Engine} }, busy: true, silence: 5 * time.Second},
		"the engine goes silent": {inside: takes(long, 0), breaks: func(t *testing.T, s *stage) {
			time.AfterFunc(time.Second, func() { s.Break(enginetest.State, enginetest.Never()) })
		}, unknown: true},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, tc.inside, func(t *testing.T, s *stage) {
				defer synctest.Wait() // What takes the capsule away may have to end yet.
				first, stop := context.WithCancel(t.Context())
				time.AfterFunc(3*time.Minute+30*time.Second, stop)
				s.maker.Run(first, s.job, s.ask("any"), s.tell()) //nolint:errcheck // the controller is stopped, and that is its error
				id := s.its(t, "one", "r1", engine.PartCapsule).ID
				if tc.breaks != nil {
					tc.breaks(t, s)
				}
				began := time.Now()
				busy, err := s.maker.Busy(t.Context(), id, cmp.Or(tc.silence, Silence))
				if busy != tc.busy || (err != nil) != tc.unknown || time.Since(began) > 2*time.Minute {
					t.Errorf("after %s it says %t, %v", time.Since(began), busy, err)
				}
			})
		})
	}
}
