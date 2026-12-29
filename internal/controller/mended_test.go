// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/disk"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
)

// TestAJobBeginsOnceItsMachineIsWell, though its image could be neither pulled nor checked for so long that
// it would wait an hour for the next try.
func TestAJobBeginsOnceItsMachineIsWell(t *testing.T) {
	t.Parallel()
	leaves := func(changes bool) breaking { // for three seconds, just after its networks changed or not
		return func(s *stand, p *Parts) func() func() {
			sound, goes := p.Networks, new(atomic.Bool)
			p.Networks = func(ctx context.Context) (hostnet.Networks, error) {
				if goes.Swap(false) {
					if changes {
						s.engine.Place(engine.KindNetwork, "of another build", nil)
						<-time.After(time.Millisecond)
					}
					time.AfterFunc(3*time.Second, s.engine.Down(false))
					<-time.After(time.Second)
				}
				return sound(ctx)
			}
			return func() func() {
				mend := s.engine.Break(enginetest.Digest, enginetest.Always(errors.New("proxyconnect tcp: connection refused")))
				return func() { mend(); goes.Store(true); s.engine.Place(engine.KindNetwork, "of a build", nil) }
			}
		}
	}
	for name, is := range map[string]breaking{
		"its networks were not read": answersOf(networksOf, hostnet.Networks{}, errors.New("no netlink")),
		"its engine began again, which made no container before": func(s *stand, _ *Parts) func() func() {
			return func() func() {
				mend := s.engine.Break(enginetest.Create, enginetest.Always(errors.New("no space")))
				return func() { up := s.engine.Down(false); s.pass(2 * time.Second); mend(); up() }
			}
		},
		"its engine went as its networks were read, and reached no registry before": leaves(false),
		"and they were read again before it was back":                               leaves(true),
		"its disk got low while the image was pulled": func(s *stand, p *Parts) func() func() {
			begin := answersOf(disksOf, []disk.Space{space(10*gib, root, inDir)}, nil)(s, p)
			return func() func() {
				pulls := s.engine.Break(enginetest.Pull, enginetest.Never())
				time.AfterFunc(time.Minute, func() { room := begin(); time.AfterFunc(30*time.Minute, func() { pulls(); room() }) })
				return func() {}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				parts := s.parts(s.asked())
				mend := is(s, &parts)()
				p := s.run(parts)
				run := s.runs(time.Minute, "linux")
				s.pass(31 * time.Minute)
				mend()
				s.pass(time.Minute)
				if s.github.Job(run).Started.IsZero() {
					s.Errorf("its job is %+v, the machine %+v, and the log says\n%s", s.github.Job(run), s.admitted(), s.logged())
				}
				p.leaves()
			})
		})
	}
}
