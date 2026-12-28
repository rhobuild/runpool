// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"testing"
	"time"
)

// TestJoin has a case for each state of a row, or none, with and without something of its
// runner on the machine, and with and without somebody who leads it and who may have cleared the
// machine of it.
func TestJoin(t *testing.T) {
	const none State = ""
	type cell struct {
		row                 State
		absent              bool // GitHub has no such runner
		there, led, cleared bool
	}
	type steps struct{ lead, remove bool }
	want := map[cell]steps{
		{row: none}:                                        {},
		{row: none, there: true}:                           {remove: true},
		{row: none, there: true, led: true}:                {}, // The book lost its row, and it may have a job.
		{row: none, led: true}:                             {}, // Its row is about to be written.
		{row: none, there: true, led: true, cleared: true}: {remove: true},

		{row: Removed}:                                       {lead: true},
		{row: Removed, there: true}:                          {lead: true, remove: true},
		{row: Removed, led: true}:                            {},
		{row: Removed, there: true, led: true}:               {remove: true},
		{row: Removed, absent: true}:                         {},
		{row: Removed, absent: true, there: true}:            {remove: true},
		{row: Removed, absent: true, led: true}:              {},
		{row: Removed, absent: true, there: true, led: true}: {remove: true},
	}
	for _, state := range []State{Creating, Provisioned, Registered, Finished} {
		for _, absent := range []bool{false, true} {
			for _, there := range []bool{false, true} {
				want[cell{state, absent, there, false, false}] = steps{lead: true}
				want[cell{state, absent, there, true, false}] = steps{}
				want[cell{state, absent, there, true, true}] = steps{remove: there}
			}
		}
	}
	for c, want := range want {
		// Beside it there is one that nothing is to be done with.
		rows, there, led := []Runner{{Name: "other", State: Registered}}, []string{"other"}, map[string]bool{"other": true}
		if c.row != none {
			r := Runner{Name: "one", State: c.row}
			if c.absent {
				r.AbsentAtGitHubSince = time.Unix(1, 0)
			}
			rows = append(rows, r)
		}
		if c.there {
			there = append(there, "one")
		}
		if c.led {
			led["one"] = !c.cleared
		}
		lead, remove := join(rows, there, led)
		got := steps{len(lead) == 1 && lead[0].Name == "one", len(remove) == 1 && remove[0] == "one"}
		if got != want || len(lead) > 1 || len(remove) > 1 {
			t.Errorf("%+v: it leads %v and removes %v; want %+v", c, lead, remove, want)
		}
	}
}

// TestARunnerIsLedOnce also when the machine has nothing more of it: who leads it still has what the
// book did not take.
func TestARunnerIsLedOnce(t *testing.T) {
	var c Crew
	first := c.claim("one")
	c.cleared("one")
	again := c.claim("one")
	c.release("one")
	if next := c.claim("one"); !first || again || !next {
		t.Errorf("it may be led at first: %t, once it was cleared: %t, once it was let go: %t", first, again, next)
	}
}
