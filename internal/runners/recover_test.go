// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"testing"
	"time"
)

// TestJoin has a case for each state of a row, or none, with and without something of its
// runner on the machine, and with and without somebody who leads it.
func TestJoin(t *testing.T) {
	const none State = ""
	type cell struct {
		row        State
		left       bool // GitHub has it no more
		there, led bool
	}
	type steps struct{ lead, remove bool }
	want := map[cell]steps{
		{row: none}:                         {},
		{row: none, there: true}:            {remove: true},
		{row: none, there: true, led: true}: {}, // The book lost its row, and it may have a job.
		{row: none, led: true}:              {}, // Its row is about to be written.

		{row: Gone}:                                     {lead: true},
		{row: Gone, there: true}:                        {lead: true, remove: true},
		{row: Gone, led: true}:                          {},
		{row: Gone, there: true, led: true}:             {remove: true},
		{row: Gone, left: true}:                         {},
		{row: Gone, left: true, there: true}:            {remove: true},
		{row: Gone, left: true, led: true}:              {},
		{row: Gone, left: true, there: true, led: true}: {remove: true},
	}
	for _, state := range []State{Creating, Ready, Ordered, Ended} {
		for _, left := range []bool{false, true} {
			for _, there := range []bool{false, true} {
				want[cell{state, left, there, false}] = steps{lead: true}
				want[cell{state, left, there, true}] = steps{}
			}
		}
	}
	for c, want := range want {
		// Beside it there is one that nothing is to be done with.
		rows, there, led := []Runner{{Name: "other", State: Ordered}}, []string{"other"}, map[string]bool{"other": true}
		if c.row != none {
			r := Runner{Name: "one", State: c.row}
			if c.left {
				r.Left = time.Unix(1, 0)
			}
			rows = append(rows, r)
		}
		if c.there {
			there = append(there, "one")
		}
		if c.led {
			led["one"] = true
		}
		lead, remove := join(rows, there, led)
		got := steps{len(lead) == 1 && lead[0].Name == "one", len(remove) == 1 && remove[0] == "one"}
		if got != want || len(lead) > 1 || len(remove) > 1 {
			t.Errorf("%+v: it leads %v and removes %v; want %+v", c, lead, remove, want)
		}
	}
}
