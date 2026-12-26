// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// counted is a store where every change of every writer has the next place.
var counted = form1 + `
CREATE TABLE changes (place INTEGER PRIMARY KEY, who TEXT NOT NULL, n INTEGER NOT NULL, UNIQUE (who, n)) STRICT;`

// count makes change n of a writer. It writes the place that it read to be the
// next one, and in two tables, so one that is lost or cut in half shows.
func count(tx *Tx, who string, n int) error {
	var last int
	if err := tx.tx.QueryRowContext(tx.ctx, "SELECT coalesce(max(place), 0) FROM changes").Scan(&last); err != nil {
		return err
	}
	if _, err := tx.tx.ExecContext(tx.ctx, "INSERT INTO changes VALUES (?, ?, ?)", last+1, who, n); err != nil {
		return err
	}
	_, err := tx.tx.ExecContext(tx.ctx, "UPDATE host SET disks_at = ?", last+1)
	return err
}

// counts gives how many changes of each writer one look sees, and all of them
// have to be whole and with none lost.
func counts(t *testing.T, s *Store) map[string]int {
	t.Helper()
	of, all := map[string]int{}, 0
	if err := s.View(t.Context(), func(v *View) error {
		rows, err := v.tx.QueryContext(v.ctx, "SELECT who, count(*), max(n) FROM changes GROUP BY who")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var who string
			var changes, last int
			if err := rows.Scan(&who, &changes, &last); err != nil {
				return err
			}
			if changes != last {
				t.Errorf("%s has %d changes, and its last one is %d", who, changes, last)
			}
			of[who] = changes
			all += changes
		}
		if err := rows.Err(); err != nil {
			return err
		}
		var last, said int
		if err := v.tx.QueryRowContext(v.ctx, "SELECT coalesce(max(place), 0), (SELECT disks_at FROM host) FROM changes").Scan(&last, &said); err != nil {
			return err
		}
		if last != all || said != all {
			t.Errorf("there are %d changes, the last place is %d, and the other table says %d", all, last, said)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return of
}

// insist makes a change again when its time ended while others wrote, as it may
// on a slow disk: SQLite has no order among those who wait. The table refuses it
// if the first one had stayed.
func insist(ctx context.Context, s *Store, who string, n int) error {
	for {
		err := s.Update(ctx, func(tx *Tx) error { return count(tx, who, n) })
		if !errors.Is(err, context.DeadlineExceeded) && code(err) != sqlite3.SQLITE_BUSY {
			return err
		}
	}
}

func code(err error) int {
	var failure *sqlite.Error
	if errors.As(err, &failure) {
		return failure.Code()
	}
	return 0
}

const theController = "the controller"

// writer makes one change of a store after another, and says the number of each
// once it was told that it is kept. It never ends by itself, or makes one for
// each line of its input when it is asked.
func writer(ctx context.Context, dir string, args []string) error {
	who, asked := args[0], len(args) > 1
	by := knows(door{mode: writes}, counted)
	if strings.HasPrefix(who, theController) {
		by = controller(counted)
	}
	s, err := by(ctx, dir)
	if err != nil {
		return err
	}
	fmt.Println("open")
	lines := bufio.NewScanner(os.Stdin)
	for n := 1; !asked || lines.Scan(); n++ {
		if err := insist(ctx, s, who, n); err != nil {
			return fmt.Errorf("change %d of %s: %w", n, who, err)
		}
		fmt.Println(n)
	}
	return errors.Join(lines.Err(), s.Close())
}

// process is a writer that has the store open.
type process struct {
	*exec.Cmd
	asks  io.WriteCloser
	says  *bufio.Scanner
	fails *strings.Builder
}

func startWriter(t *testing.T, dir, who string, more ...string) process {
	t.Helper()
	p := process{Cmd: child(t, "write", append([]string{dir, who}, more...)...), fails: &strings.Builder{}}
	p.Stderr = p.fails
	in, err := p.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	p.asks, p.says = in, bufio.NewScanner(out)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	if !p.says.Scan() || p.says.Text() != "open" {
		t.Fatalf("%s did not open the store: %s", who, p.end())
	}
	return p
}

// end tells how a process ended, and ends one that did not.
func (p process) end() string {
	p.Process.Kill() //nolint:errcheck // it may have ended, and Wait says how
	return fmt.Sprintf("%v\n%s", p.Wait(), p.fails)
}

// TestAKilledControllerLosesNothingThatItTold kills one in each round after
// another number of changes, wherever it is by then. All that it told is there,
// and at most one change more, which it had no time to tell. A command that has
// the store open meanwhile goes on at once.
func TestAKilledControllerLosesNothingThatItTold(t *testing.T) {
	const rounds = 6
	for name, stays := range map[string]bool{"alone": false, "with a command beside it": true} {
		t.Run(name, func(t *testing.T) {
			dir := lived(t, counted)
			var command *Store
			if stays {
				command = enter(t, knows(door{mode: writes}, counted), dir)
			}
			for round := 1; round <= rounds; round++ {
				who := fmt.Sprint(theController, " ", round)
				p := startWriter(t, dir, who)
				told := 0
				for p.says.Scan() {
					if told++; told != round {
						continue
					}
					if err := p.Process.Kill(); err != nil {
						t.Fatal(err)
					}
					if stays {
						if err := insist(t.Context(), command, "a command", round); err != nil {
							t.Fatal(err)
						}
					}
				}
				if err := p.Wait(); !killed(err) {
					t.Fatalf("%s was not killed: %v\n%s", who, err, p.fails)
				}
				s := enter(t, controller(counted), dir)
				got := counts(t, s)
				if held := got[who]; held < told || held > told+1 {
					t.Errorf("%s told %d changes, and the store has %d", who, told, held)
				}
				if stays && got["a command"] != round {
					t.Errorf("the command made %d changes, and the store has %d", round, got["a command"])
				}
				holds(t, s, "PRAGMA integrity_check", "ok")
				closed(t, s)
			}
		})
	}
}

// TestWritersAtOnceLoseNothing asks three processes for a change at the same
// time, again and again: one that writes as fast as it can would leave no turn
// to the others. Who goes first is left open, and a look meanwhile sees whole
// changes alone.
func TestWritersAtOnceLoseNothing(t *testing.T) {
	const rounds = 30
	dir := lived(t, counted)
	writers := map[string]process{}
	for _, who := range []string{theController, "a command", "another command"} {
		writers[who] = startWriter(t, dir, who, "asked")
	}
	reader := enter(t, knows(door{mode: reads}, counted), dir)
	for round := 1; round <= rounds; round++ {
		want := map[string]int{}
		for who, w := range writers {
			want[who] = round
			if _, err := fmt.Fprintln(w.asks, "one more"); err != nil {
				t.Fatal(err)
			}
		}
		counts(t, reader)
		for who, w := range writers {
			if !w.says.Scan() || w.says.Text() != strconv.Itoa(round) {
				t.Fatalf("%s says %q in round %d: %s", who, w.says.Text(), round, w.end())
			}
		}
		if got := counts(t, reader); !maps.Equal(got, want) {
			t.Fatalf("the store has %v; want %v", got, want)
		}
	}
	for who, w := range writers {
		w.asks.Close() // so it ends
		if err := w.Wait(); err != nil {
			t.Errorf("%s ended with %v\n%s", who, err, w.fails)
		}
	}
	holds(t, reader, "PRAGMA integrity_check", "ok")
}

// TestALookThatStaysHoldsNobody writes more, during one look, than what SQLite
// lets its log grow to. The log can only be emptied once the look has ended, and
// then it has to be: it is on the disk that the jobs fill.
func TestALookThatStaysHoldsNobody(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := t.TempDir()
		s, reader := enter(t.T, Open, dir), enter(t.T, OpenReadOnly, dir)
		n, start := 0, time.Now()
		write := func(times int) (log int64) {
			for range times {
				n++
				update(t.T, s, func(tx *Tx) error {
					if err := rename(tx, strconv.Itoa(n)); err != nil {
						return err
					}
					_, err := tx.tx.ExecContext(tx.ctx, "UPDATE host SET admission_text = ?", strings.Repeat(strconv.Itoa(n%10), 1<<20))
					return err
				})
			}
			if waited := time.Since(start); waited > 0 {
				t.Fatalf("the changes waited %s", waited)
			}
			file, err := os.Stat(filepath.Join(dir, File+"-wal"))
			if err != nil {
				t.Fatal(err)
			}
			return file.Size()
		}
		var log int64
		if err := reader.View(t.Context(), func(v *View) error {
			before, err := v.q.Instance(v.ctx)
			if err != nil {
				return err
			}
			log = write(5)
			after, err := v.q.Instance(v.ctx)
			if after != before {
				t.Errorf("one look sees %q, and then %q", before, after)
			}
			return err
		}); err != nil {
			t.Error(err)
		}
		if got := named(t.T, reader); got != "5" {
			t.Errorf("the next look sees %q", got)
		}
		if grown := write(10); grown > 2*log {
			t.Errorf("the log had %d bytes when the look ended, and has %d after ten changes more", log, grown)
		}
	})
}
