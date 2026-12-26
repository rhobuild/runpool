// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"context"
	"testing"
)

// A test may change no link of its machine, so what is asked here is that the
// kernel takes the question from whoever has no capability, that the first
// look is asked for, and that the end is a good one.
func TestTheNewsAreHeardWithNoCapability(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	heard := make(chan struct{}, 1)
	ended := make(chan error, 1)
	go func() {
		ended <- News(ctx, func() {
			select {
			case heard <- struct{}{}:
			default:
			}
		})
	}()
	select {
	case <-heard:
	case err := <-ended:
		t.Fatalf("it ended with %v", err)
	}
	cancel()
	if err := <-ended; err != nil {
		t.Errorf("it was told to end, and says %v", err)
	}
}
