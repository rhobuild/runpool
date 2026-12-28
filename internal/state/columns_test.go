// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"fmt"
	"strings"
	"testing"
)

// TestAColumnThatCannotBeReadIsNamed, or whoever has to mend the store by hand would
// look at another one. The columns are asked of the store, so a new one is judged with
// no word here.
func TestAColumnThatCannotBeReadIsNamed(t *testing.T) {
	dir := t.TempDir()
	s := enter(t, Open, dir)
	live(t, s)
	closed(t, s)
	// The two that are read to be written again say it too.
	writers := map[string]func(*Tx) error{
		"unserved_targets_json": func(tx *Tx) error { return tx.RecordUnservedTargets(nil) },
		"job_json":              func(tx *Tx) error { return tx.RecordJobStarted(1, "open", Job{Name: "test"}) },
	}
	for _, c := range columns(t, enter(t, OpenReadOnly, dir)) {
		if !strings.HasSuffix(c.name, "_json") {
			continue
		}
		t.Run(c.table+"."+c.name, func(t *testing.T) {
			other := t.TempDir()
			copied(t, dir, other)
			byHand(t, other, fmt.Sprintf(`UPDATE %[1]s SET %[2]s = iif(json_type(%[2]s) = 'array', '[{"nobody": 1}]', '{"nobody": 1}')`, c.table, c.name))
			names := func(who string, err error) {
				t.Helper()
				if err == nil || !strings.Contains(err.Error(), "the column "+c.name+": ") {
					t.Errorf("%s gives the error %v, which does not name %s", who, err, c.name)
				}
			}
			_, err := told(t, other)
			names("a look", err)
			if write := writers[c.name]; write != nil {
				names("a change", enter(t, Open, other).Update(t.Context(), write))
				delete(writers, c.name)
			}
		})
	}
	if len(writers) > 0 {
		t.Errorf("%d columns that are read to be written again are not in the store", len(writers))
	}
}
