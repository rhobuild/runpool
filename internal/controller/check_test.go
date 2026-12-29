// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/isolation"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// TestAStartClearsWhatAKilledDoctorLeft, also one that is killed only after it. That keeps no job waiting.
func TestAStartClearsWhatAKilledDoctorLeft(t *testing.T) {
	t.Parallel()
	for name, first := range map[string]error{"it was killed": nil, "it goes on": ErrNotAlone, "nobody knows": errors.New("no list of names")} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			play(t, nil, func(s *stand) {
				s.engine.Place(engine.KindNetwork, "runpool-doctor-uplink", engine.Owner{Instance: "doctor", Part: engine.PartUplink}.Labels())
				var later atomic.Bool
				parts := s.parts(s.asked())
				parts.Take = func(_ context.Context, instance string) (io.Closer, error) {
					if instance != "doctor" {
						s.Errorf("the start takes the name %q", instance)
					}
					if first != nil && !later.Load() {
						return nil, first
					}
					return named(func() {}), nil
				}
				p := s.run(parts)
				is := func(there bool) {
					s.Helper()
					s.pass(time.Minute)
					left := slices.ContainsFunc(s.engine.Left(), func(o engine.Object) bool { return o.Owner.Instance == "doctor" })
					if now := s.admitted(); left != there || now.State != state.AdmissionOpen {
						s.Errorf("what the doctor left is there: %t, and the machine is %+v", left, now)
					}
				}
				is(first != nil)
				later.Store(true)
				is(false)
				p.leaves()
			})
		})
	}
}

// TestTheCheckAfterAStartIsOfAJobThatCanBegin, though the image of each profile is in force from before. One
// whose files are wrong by now, or that is too large, may name a wrong proxy too, and would keep the jobs of
// the others waiting.
func TestTheCheckAfterAStartIsOfAJobThatCanBegin(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		f := s.asked()
		small, large := whole("small"), whole("large")
		small.Memory = 2 << 30
		f.Profiles, f.Targets[0].Profiles = []config.Profile{small, large}, []string{"small", "large"}
		parts, checked := s.parts(f), ""
		parts.Image = s.engine.Publish("ghcr.io/actions/runner:2", engine.Image{Architecture: "amd64", User: "runner", Folder: "/home/runner"},
			map[string]enginetest.Program{protocol.HelperPath: s.helper}, nil)
		parts.Check = func(_ context.Context, _ capsule.Maker, a isolation.Asked) (v isolation.Verdict, err error) {
			for _, r := range s.rows() {
				if r.Name == a.Job.Runner {
					checked = r.Profile
				}
			}
			return v, nil
		}
		for _, tc := range []struct {
			change func()
			as     string
		}{
			{func() {}, "small"},
			{func() { parts.Files[0].Err = errors.New("no such file") }, "large"},
			{func() { parts.Files[0].Err, f.Profiles[0].CPU = nil, 64e9 }, "large"},
		} {
			tc.change()
			checked = ""
			p := s.run(parts)
			s.pass(5 * time.Minute)
			p.leaves()
			if checked != tc.as {
				s.Errorf("the machine was checked as a job of %q; want %q. The log says\n%s", checked, tc.as, s.logged())
			}
		}
	})
}
