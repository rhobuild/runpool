// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
)

// TestOneGatewayIsEndedAndNoOther, at once though it does not hear, and its job goes on.
func TestOneGatewayIsEndedAndNoOther(t *testing.T) {
	lead(t, &gateways{}, func(t *testing.T, s *stage) {
		job, others := s.begin(t, "one", "r1"), []began{s.begin(t, "one", "r2"), s.begin(t, "two", "r1")}
		waits := s.job // and its gateway does not run yet
		waits.Runner = "r3"
		if _, err := s.Create(t.Context(), s.maker.gateway(waits)); err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		s.maker.Engine = deaf{s.Engine, func(of engine.Owner) bool { return of.Part != engine.PartGateway }}
		for _, one := range [][2]string{{"one", "r1"}, {"one", "r3"}, {"one", "r1"}, {"one", ""}, {engine.AnyInstance, "r2"}} {
			if err := s.maker.EndGateway(t.Context(), one[0], one[1]); err != nil {
				t.Errorf("of the runner %q of %q it says %v", one[1], one[0], err)
			}
		}
		s.maker.Engine = s.Engine
		if long := time.Since(began); long != 0 {
			t.Errorf("it took %s", long)
		}
		var left []engine.Owner
		for _, one := range s.Left() {
			if one.Owner.Part == engine.PartGateway {
				left = append(left, one.Owner)
			}
		}
		if want := []engine.Owner{{Instance: "one", Part: engine.PartGateway, Runner: "r2"}, {Instance: "two", Part: engine.PartGateway, Runner: "r1"}}; !slices.Equal(left, want) {
			t.Errorf("these gateways are left: %+v", left)
		}
		job.goesOn(t)
		for _, other := range others {
			other.goesOn(t)
		}
		for _, silent := range []enginetest.Call{enginetest.Owned, enginetest.Remove} {
			mend := s.Break(silent, enginetest.Never())
			began = time.Now()
			says := "the gateway of r2: the engine did not answer in 30s"
			if err := s.maker.EndGateway(t.Context(), "one", "r2"); err == nil || err.Error() != says || time.Since(began) != findTime {
				t.Errorf("with no answer of %s it says %v after %s", silent, err, time.Since(began))
			}
			mend()
		}
	})
}
