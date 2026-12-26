// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"testing"

	order "github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/legacy/capsule/protocol"
)

// TestTheCodeOfNoRunnerIsOne, whichever program the capsule was started with: a
// controller that starts again reads how a capsule ended by its code alone.
func TestTheCodeOfNoRunnerIsOne(t *testing.T) {
	if order.NoRunner != protocol.AbortedExitCode {
		t.Errorf("a helper says %d and a supervisor %d", order.NoRunner, protocol.AbortedExitCode)
	}
}
