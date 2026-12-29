// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// TestEveryFormIsInTheProgram: sqlc reads the folder and the program its list,
// so a file that the list lacks would give queries of a table that is not made.
func TestEveryFormIsInTheProgram(t *testing.T) {
	want := map[string]string{}
	for i, form := range forms() {
		want[fmt.Sprintf("%06d.sql", i+1)] = form
	}
	have := contents(t, "forms")
	for name, text := range have {
		if want[name] != text {
			t.Errorf("forms/%s is not in the program, or not in its place", name)
		}
	}
	if len(have) != len(want) {
		t.Errorf("the program has %d forms and the folder %d files", len(want), len(have))
	}
}

// TestWhatSQLCReadsIsASCII: sqlc 1.31.1 loses its place after a character of
// several bytes, and blames a line far below it.
func TestWhatSQLCReadsIsASCII(t *testing.T) {
	for _, folder := range []string{"forms", "query"} {
		for name, text := range contents(t, folder) {
			if i := slices.IndexFunc([]byte(text), func(b byte) bool { return b >= 0x80 }); i >= 0 {
				t.Errorf("%s/%s has %q", folder, name, text[i:min(i+4, len(text))])
			}
		}
	}
}

// told is all that a store says to who opens it, and the ids of the next scale
// set and the next runner, which say how many there were. Nothing that it writes
// for that stays.
func told(t *testing.T, dir string) (string, error) {
	t.Helper()
	s, err := Open(t.Context(), dir)
	if err != nil {
		return "", err
	}
	defer s.Close()
	all, undone := s.Instance(), errors.New("nothing of it stays")
	err = s.Update(t.Context(), func(tx *Tx) error {
		h, err := tx.Host()
		images, failed := tx.Images()
		sets, lost := tx.ScaleSets()
		runners, missed := tx.Runners()
		volumes, gone := tx.Volumes()
		loops, silent := tx.Loops()
		set, uncounted := tx.q.NextScaleSetID(tx.ctx)
		runner, unnumbered := tx.q.NextRunnerID(tx.ctx)
		text, unwritten := encode([]any{h, images, sets, runners, volumes, loops, set, runner})
		all += text
		return cmp.Or(errors.Join(err, failed, lost, missed, gone, silent, uncounted, unnumbered, unwritten), undone)
	})
	if errors.Is(err, undone) {
		err = nil
	}
	return all, err
}

// live writes all that a store can keep, by its own functions. What goes wrong
// goes last, since a column that says why has its default when all is well.
func live(t *testing.T, s *Store) {
	t.Helper()
	update(t, s, func(tx *Tx) error {
		return errors.Join(tx.RecordControllerStarted(), tx.RecordDisks(disks), tx.RecordDisksError("the disk does not answer"),
			tx.RecordHostCIDRs(hostCIDRs), tx.RecordEngine(engine), tx.RecordIsolationCheck("userns", []string{"udp over IPv6"}, []string{"memory"}),
			tx.CloseAdmission("disk_low", "10 GiB are free"),
			tx.RecordUnservedTargets([]UnservedTarget{{URL: "https://github.com/example", ErrorInfo: ErrorInfo{Code: "credential_refused"}}}))
	})
	update(t, s, inOrder(
		func(tx *Tx) error {
			return errors.Join(tx.ProposeImage(NewImage{Reference: java, Digest: "1", RunnerVersion: "2.339.1", RunnerPublishedAt: now()}),
				tx.ProposeImage(NewImage{Reference: java + "-slim", Digest: "2", Preexisting: true}))
		}, passes("1"), makesCurrent("1"),
		func(tx *Tx) error { _, err := tx.RecordImageStartFailure(java, "1"); return err }, finishesJob("1"),
		func(tx *Tx) error { return tx.RecordRunnerEOL("2.339.1", now(), EOLFromRunpool) },
		func(tx *Tx) error { return tx.SetImageError(java, "1", "image_missing", "the registry answers 401") }))
	update(t, s, inOrder(adds(wanted), func(tx *Tx) error { return tx.MarkScaleSetServing(1, 7) }, adds(ofEnterprise("example")),
		func(tx *Tx) error {
			return errors.Join(tx.RecordContact(1), tx.RecordAssignedJobs(1, 2, now()), tx.RecordRequestedLabels(1, []string{"gpu"}, now()))
		},
		func(tx *Tx) error { _, err := tx.RecordStartFailure(1, time.Minute); return err },
		func(tx *Tx) error {
			return errors.Join(tx.SetSessionError(1, "no answer came"), tx.SetRunnerError(1, "GitHub answers 500", time.Minute))
		},
		func(tx *Tx) error { return tx.SetScaleSetError(1, "credential_refused", "GitHub answers 401") }))
	code := 137
	update(t, s, inOrder(works("over but at GitHub", 1), says(1), func(tx *Tx) error { return tx.SetGatewayError(1, "no answer", now()) },
		completes("over but at GitHub", Job{Name: "test"}), finishes(1, End{ExitCode: &code, StopReason: "job_timeout"}), removes(1),
		works("open", 2), isAbsent(2)))
	var freed, kept string
	letsIn := but(func(n *NewScaleSet) { n.RunnerGroup = RunnerGroup{GitHubID: 4, Name: "open", Public: true} })
	update(t, s, inOrder(adds(ofRepository(71)), adds(letsIn), takes(3, "one before", &freed), takes(3, "one at work", &kept), finishes(3, End{}), removes(3)))
	update(t, s, inOrder(works("over with its job", 5), completes("over with its job", Job{Name: "test"}), finishes(5, End{}), isAbsent(5), removes(5)))
	update(t, s, inOrder(measures(kept, 5e9), retiresVolume(kept), beats(LoopCount, "the engine does not answer")))
}

// TestEveryColumnIsWrittenAndRead asks the store for its columns, so a new one
// is judged with no word here. One that nobody writes has its default in each
// row, and one that nobody reads can change without a sign.
func TestEveryColumnIsWrittenAndRead(t *testing.T) {
	dir := t.TempDir()
	s := enter(t, Open, dir)
	live(t, s)
	closed(t, s)
	want, err := told(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	lived := enter(t, OpenReadOnly, dir)
	for _, c := range columns(t, lived) {
		t.Run(c.table+"."+c.name, func(t *testing.T) {
			if c.written(t, lived) == 0 {
				t.Error("nobody writes it")
			}
			other := t.TempDir()
			copied(t, dir, other)
			// A key goes past that of every other row.
			change := map[string]string{"INTEGER": "coalesce(%[2]s, 0) + 1000", "TEXT": "coalesce(%[2]s, '') || '0'"}[c.kind]
			if change == "" {
				t.Fatalf("no change is known for a column of %s", c.kind)
			}
			byHand(t, other, fmt.Sprintf("PRAGMA ignore_check_constraints = 1; UPDATE %[1]s SET %[2]s = "+change, c.table, c.name))
			if got, err := told(t, other); err == nil && got == want {
				t.Error("nobody reads it: it changed, and the store says the same")
			}
		})
	}
}

type column struct{ table, name, kind, unset string }

// written counts the rows where it has something else than its default.
func (c column) written(t *testing.T, s *Store) (rows int) {
	t.Helper()
	if err := s.db.QueryRow(fmt.Sprintf("SELECT count(*) FROM %s WHERE %s IS NOT %s", c.table, c.name, c.unset)).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func columns(t *testing.T, s *Store) []column {
	t.Helper()
	rows, err := s.db.Query(`SELECT t.name, c.name, c.type, coalesce(c.dflt_value, 'NULL')
		FROM sqlite_schema AS t, pragma_table_info(t.name) AS c WHERE t.type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var all []column
	for rows.Next() {
		var c column
		if err := rows.Scan(&c.table, &c.name, &c.kind, &c.unset); err != nil {
			t.Fatal(err)
		}
		all = append(all, c)
	}
	if err := rows.Err(); err != nil || len(all) == 0 {
		t.Fatalf("the store has %d columns, %v", len(all), err)
	}
	return all
}
