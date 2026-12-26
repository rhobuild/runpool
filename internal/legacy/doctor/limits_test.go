// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package doctor

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/legacy/config"
)

// keptNetwork is a daemon that makes the probe and never answers its removal.
type keptNetwork struct{ fakeNetworkProbe }

func (*keptNetwork) RemoveNetwork(ctx context.Context, _ string) error {
	<-ctx.Done()
	return ctx.Err()
}

// TestAProbeThatStaysIsGivenUp, and told, since a person has to remove it. The
// removal has a limit of its own because it outlives the call that made it.
func TestAProbeThatStaysIsGivenUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		result := checkIsolatedBridge(t.Context(), &keptNetwork{}, &config.Config{})
		if took := time.Since(start); took != 30*time.Second {
			t.Errorf("it was given up after %s; want 30s", took)
		}
		if result.Status != Fail || result.Fix == "" {
			t.Errorf("a network that stays is told as %+v", result)
		}
	})
}
