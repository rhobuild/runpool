// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"sync"
	"testing"
)

// TestTheRaceDetectorKnowsASharedMap: these tests have the driver of SQLite, most of
// it compiled without the detector. With a sync.Map that was taken from there, what
// one goroutine puts in it and another one reads would be told as a race.
func TestTheRaceDetectorKnowsASharedMap(t *testing.T) {
	for want := range 100 {
		var shared sync.Map
		go func() {
			mine := new(int)
			*mine = want
			shared.Store("key", mine)
		}()
		var got any
		for got == nil {
			got, _ = shared.Load("key")
		}
		if n, ok := got.(*int); !ok || *n != want {
			t.Fatalf("the map has %v; want what was put in it", got)
		}
	}
}
