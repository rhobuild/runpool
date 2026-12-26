// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var (
	disks    = []Disk{{Holds: []string{"images", "volumes"}, Free: 90e9}, {Holds: []string{"state"}, Free: 1 << 30}}
	networks = []netip.Prefix{netip.MustParsePrefix("172.17.0.0/16"), netip.MustParsePrefix("192.168.1.0/24")}
	engine   = Engine{Name: "docker", Version: "29.10.2", JobsOutliveRestart: true, Size: Size{CPU: 8e9, Memory: 25e9, Swap: 1 << 30}}
)

func update(t *testing.T, s *Store, do func(*Tx) error) {
	t.Helper()
	if err := s.Update(t.Context(), do); err != nil {
		t.Fatal(err)
	}
}

func machine(t *testing.T, s *Store) (h Host) {
	t.Helper()
	if err := s.View(t.Context(), func(v *View) (err error) { h, err = v.Host(); return err }); err != nil {
		t.Fatal(err)
	}
	return h
}

func same[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: %+v; want %+v", what, got, want)
	}
}

// now is the moment that a store gives, for a clock that stands still.
func now() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }

// TestWhatIsKnownIsGivenBack: also after the store is opened again, by whoever
// only tells. All that one change wrote has one moment.
func TestWhatIsKnownIsGivenBack(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := t.TempDir()
		s := enter(t.T, Open, dir)
		same(t.T, "a new store", machine(t.T, s),
			Host{Disks: []Disk{}, Networks: []netip.Prefix{}, ProofFailed: []string{}, Entries: []Entry{}})
		t.pass(time.Minute)
		began := now()
		update(t.T, s, func(tx *Tx) error {
			for _, write := range []func() error{
				func() error { return tx.DisksMeasured(disks) },
				func() error { return tx.NetworksProven(networks) },
				func() error { return tx.EngineSeen(engine) },
				func() error { return tx.Proved(nil) },
				tx.OpenAdmission,
				func() error { return tx.EntriesClosed(nil) },
			} {
				if err := write(); err != nil {
					return err
				}
				t.pass(100 * time.Millisecond)
			}
			return nil
		})
		closed(t.T, s)
		same(t.T, "the store", machine(t.T, enter(t.T, OpenReadOnly, dir)), Host{
			Disks: disks, DisksAt: began,
			Networks: networks, NetworksAt: began,
			Engine:  engine,
			ProofAt: began, ProofFailed: []string{},
			Admission: Admission{Open: true, Trouble: Trouble{Since: began}},
			Entries:   []Entry{},
		})
	})
}

func TestAFailedMeasureKeepsTheLastOne(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		measured := now()
		update(t.T, s, func(tx *Tx) error { return tx.DisksMeasured(disks) })
		t.pass(time.Minute)
		failed := now()
		update(t.T, s, func(tx *Tx) error { return tx.DisksUnmeasured("the disk does not answer") })
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.DisksUnmeasured("the disk left") })
		h := machine(t.T, s)
		same(t.T, "the last good measure", h.Disks, disks)
		same(t.T, "its moment", h.DisksAt, measured)
		same(t.T, "why the last one failed", h.DisksError, "the disk left")
		same(t.T, "since when they fail", h.DisksSince, failed)

		t.pass(time.Minute)
		again := now()
		update(t.T, s, func(tx *Tx) error { return tx.DisksMeasured(disks[:1]) })
		h = machine(t.T, s)
		same(t.T, "the new measure", h.Disks, disks[:1])
		same(t.T, "its moment", h.DisksAt, again)
		if h.DisksError != "" || !h.DisksSince.IsZero() {
			t.Errorf("a good measure leaves %q since %s", h.DisksError, h.DisksSince)
		}
	})
}

func TestAProofThatFailsSaysSinceWhen(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		failed := now()
		update(t.T, s, func(tx *Tx) error { return tx.Proved([]string{"network", "memory"}) })
		t.pass(time.Minute)
		last := now()
		update(t.T, s, func(tx *Tx) error { return tx.Proved([]string{"memory"}) })
		h := machine(t.T, s)
		same(t.T, "what failed", h.ProofFailed, []string{"memory"})
		same(t.T, "the last proof", h.ProofAt, last)
		same(t.T, "since when it fails", h.ProofSince, failed)

		update(t.T, s, func(tx *Tx) error { return tx.Proved(nil) })
		if h := machine(t.T, s); len(h.ProofFailed) > 0 || !h.ProofSince.IsZero() {
			t.Errorf("a proof that passed leaves %v since %s", h.ProofFailed, h.ProofSince)
		}
	})
}

func TestAdmissionSaysSinceWhen(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		start := time.Now()
		for _, step := range []struct {
			name  string
			do    func(*Tx) error
			open  bool
			code  string
			since time.Duration // after the first step, each of which is a minute later
		}{
			{"it closes before it ever opened", closes("disk_unmeasured", "no measure yet"), false, "disk_unmeasured", 0},
			{"the same with another text", closes("disk_unmeasured", "the disk left"), false, "disk_unmeasured", 0},
			{"another reason", closes("disk_low", "10 GiB are free"), false, "disk_low", 2 * time.Minute},
			{"it opens", (*Tx).OpenAdmission, true, "", 3 * time.Minute},
			{"it is still open", (*Tx).OpenAdmission, true, "", 3 * time.Minute},
			{"the former reason comes back", closes("disk_low", "9 GiB are free"), false, "disk_low", 5 * time.Minute},
		} {
			update(t.T, s, step.do)
			a := machine(t.T, s).Admission
			if a.Open && a.Text != "" {
				t.Errorf("%s: it is open, and the text is %q", step.name, a.Text)
			}
			if a.Open != step.open || a.Code != step.code || a.Since.Sub(start.Truncate(time.Millisecond)) != step.since {
				t.Errorf("%s: open is %t and the code %q since %s; want %t, %q and %s", step.name,
					a.Open, a.Code, a.Since.Sub(start), step.open, step.code, step.since)
			}
			t.pass(time.Minute)
		}
		same(t.T, "the text", machine(t.T, s).Admission.Text, "9 GiB are free")
	})
}

func closes(code, text string) func(*Tx) error {
	return func(tx *Tx) error { return tx.CloseAdmission(code, text) }
}

func TestAnEntryIsToldFromWhenItClosed(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		entry := func(url, group, code, text string, since time.Time) Entry {
			return Entry{url, group, Trouble{code, text, since}}
		}
		keeps := func(entries ...Entry) {
			t.Helper()
			update(t.T, s, func(tx *Tx) error { return tx.EntriesClosed(entries) })
			same(t.T, "the entries", machine(t.T, s).Entries, append([]Entry{}, entries...))
		}
		const app, site = "https://github.com/example/app", "https://github.com/example"
		first := now()
		keeps(entry(app, "", "credential_refused", "GitHub answered 401", first),
			entry(site, "builders", "runner_group_missing", "there is none", first))
		t.pass(time.Minute + time.Microsecond) // a moment is in whole milliseconds here too
		second := now()
		keeps(entry(site, "builders", "credential_refused", "GitHub answered 401", second), // another trouble
			entry(site, "testers", "runner_group_missing", "there is none", second), // another entry
			entry(app, "", "credential_refused", "GitHub answered 403", first))      // the same goes on
		t.pass(time.Minute)
		keeps(entry(app, "", "credential_refused", "GitHub answered 403", first))
		keeps()
		t.pass(time.Minute)
		keeps(entry(app, "", "credential_refused", "GitHub answered 403", now())) // it had opened

		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error {
			return tx.EntriesClosed([]Entry{entry(site, "", "credential_refused", "", first)})
		})
		same(t.T, "the moment, which its writer does not give", machine(t.T, s).Entries[0].Since, now())
	})
}

func TestATextIsCut(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	for name, test := range map[string]struct{ text, want string }{
		"short":                    {"é", "é"},
		"whole":                    {strings.Repeat("é", textLimit/2), strings.Repeat("é", textLimit/2)},
		"long":                     {strings.Repeat("a", textLimit+1), strings.Repeat("a", textLimit)},
		"long, inside a character": {"a" + strings.Repeat("é", textLimit), "a" + strings.Repeat("é", textLimit/2-1)},
		"with a broken character":  {"a\xffb", "a\uFFFDb"},
	} {
		update(t, s, func(tx *Tx) error { return tx.DisksUnmeasured(test.text) })
		update(t, s, closes("code", test.text))
		update(t, s, func(tx *Tx) error {
			return tx.EntriesClosed([]Entry{{Trouble: Trouble{Code: "code", Text: test.text}}})
		})
		h := machine(t, s)
		for where, got := range map[string]string{
			"disks": h.DisksError, "admission": h.Admission.Text, "entries": h.Entries[0].Text} {
			if got != test.want {
				t.Errorf("%s, %s: %d bytes, valid: %t; want %d", name, where, len(got), utf8.ValidString(got), len(test.want))
			}
		}
	}
}

// TestTheNamesInsideAColumnAreOfTheForm: a store that a former version wrote is
// read by these names, so another name, or one more, needs a new form.
func TestTheNamesInsideAColumnAreOfTheForm(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		live(t.T, s)
		for column, want := range map[string]string{
			"disks_json":        `[{"holds":["images","volumes"],"free":90000000000},{"holds":["state"],"free":1073741824}]`,
			"networks_json":     `["172.17.0.0/16","192.168.1.0/24"]`,
			"engine_json":       `{"name":"docker","version":"29.10.2","jobsOutliveRestart":true,"size":{"cpu":8000000000,"memory":25000000000,"swap":1073741824}}`,
			"proof_failed_json": `["memory"]`,
			"entries_json":      `[{"url":"https://github.com/example","group":"","code":"credential_refused","text":"","since":"2000-01-01T00:00:00Z"}]`,
		} {
			var got string
			if err := s.db.QueryRow("SELECT " + column + " FROM host").Scan(&got); err != nil {
				t.Fatal(err)
			}
			same(t.T, column, got, want)
		}
	})
}

// TestWhatNeverWasIsZeroInARow: what writes a time and what reads it agree on it.
func TestWhatNeverWasIsZeroInARow(t *testing.T) {
	at := time.UnixMilli(1).UTC()
	same(t, "never", []int64{stamp(time.Time{}), stamp(at)}, []int64{0, 1})
	same(t, "read again", []time.Time{moment(0), moment(1)}, []time.Time{{}, at})
}

// TestAFailureWithNoReasonIsRefused: in the row it would be the same as none.
func TestAFailureWithNoReasonIsRefused(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	for name, do := range map[string]func(*Tx) error{
		"disks":     func(tx *Tx) error { return tx.DisksUnmeasured("") },
		"admission": closes("", "a text"),
		"entries":   func(tx *Tx) error { return tx.EntriesClosed([]Entry{{URL: "https://github.com/example"}}) },
	} {
		if err := s.Update(t.Context(), do); err == nil {
			t.Errorf("%s: it was kept", name)
		}
	}
}

func TestAnUnknownFieldIsRefused(t *testing.T) {
	for name, text := range map[string]string{
		"a field": `{"name": "docker", "cores": 8}`, "what follows": `{"name": "docker"} {}`,
		"a repeated one": `{"name": "docker", "name": "another"}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			closed(t, enter(t, Open, dir))
			byHand(t, dir, "UPDATE host SET engine_json = '"+text+"'")
			if err := enter(t, OpenReadOnly, dir).View(t.Context(), func(v *View) error {
				h, err := v.Host()
				if err == nil {
					t.Errorf("it gives %+v", h.Engine)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestWhatCannotBeReadIsNotReplaced: the moments of the entries before would go
// with it, and nobody would know.
func TestWhatCannotBeReadIsNotReplaced(t *testing.T) {
	dir := t.TempDir()
	closed(t, enter(t, Open, dir))
	byHand(t, dir, `UPDATE host SET entries_json = '[{"url": "https://github.com/example", "team": "a"}]'`)
	s := enter(t, Open, dir)
	if err := s.Update(t.Context(), func(tx *Tx) error { return tx.EntriesClosed(nil) }); err == nil {
		t.Error("a list with a field that nobody knows was replaced")
	}
}
