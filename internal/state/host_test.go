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
	disks     = []Disk{{Holds: []string{"images", "volumes"}, FreeBytes: 90e9}, {Holds: []string{"state"}, FreeBytes: 1 << 30}}
	hostCIDRs = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24"), netip.MustParsePrefix("192.168.1.0/24")}
	engine    = Engine{ID: "one", Name: "docker", Version: "29.10.2", Architecture: "arm64", LiveRestore: true, Capacity: Resources{NanoCPUs: 8e9, MemoryBytes: 25e9, SwapBytes: 1 << 30}}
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
			Host{Disks: []Disk{}, HostCIDRs: []netip.Prefix{}, IsolationUnheard: []string{}, IsolationFailures: []string{}, Admission: Admission{State: AdmissionUnknown}, UnservedTargets: []UnservedTarget{}})
		t.pass(time.Minute)
		began := now()
		update(t.T, s, func(tx *Tx) error {
			for _, write := range []func() error{
				tx.RecordControllerStarted,
				func() error { return tx.RecordDisks(disks) },
				func() error { return tx.RecordHostCIDRs(hostCIDRs) },
				func() error { return tx.RecordEngine(engine) },
				func() error { return tx.RecordIsolationCheck("userns", []string{"udp over IPv6"}, nil) },
				tx.OpenAdmission,
				func() error { return tx.RecordUnservedTargets(nil) },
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
			ControllerHeardSince: began, StartingSince: began,
			Disks: disks, DisksMeasuredAt: began,
			HostCIDRs: hostCIDRs, HostCIDRsAppliedAt: began,
			Engine:               engine,
			CheckedIsolationMode: "userns", IsolationCheckedAt: began, IsolationUnheard: []string{"udp over IPv6"}, IsolationFailures: []string{},
			Admission:       Admission{State: AdmissionOpen, ChangedAt: began},
			UnservedTargets: []UnservedTarget{},
		})
	})
}

func TestAFailedMeasureKeepsTheLastOne(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		measured := now()
		update(t.T, s, func(tx *Tx) error { return tx.RecordDisks(disks) })
		t.pass(time.Minute)
		failed := now()
		update(t.T, s, func(tx *Tx) error { return tx.RecordDisksError("the disk does not answer") })
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.RecordDisksError("the disk left") })
		h := machine(t.T, s)
		same(t.T, "the last good measure", h.Disks, disks)
		same(t.T, "its moment", h.DisksMeasuredAt, measured)
		same(t.T, "why the last one failed", h.DisksError, "the disk left")
		same(t.T, "since when they fail", h.DisksErrorSince, failed)

		t.pass(time.Minute)
		again := now()
		update(t.T, s, func(tx *Tx) error { return tx.RecordDisks(disks[:1]) })
		h = machine(t.T, s)
		same(t.T, "the new measure", h.Disks, disks[:1])
		same(t.T, "its moment", h.DisksMeasuredAt, again)
		if h.DisksError != "" || !h.DisksErrorSince.IsZero() {
			t.Errorf("a good measure leaves %q since %s", h.DisksError, h.DisksErrorSince)
		}
	})
}

func TestACheckThatFailsSaysSinceWhen(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		failed := now()
		update(t.T, s, func(tx *Tx) error { return tx.RecordIsolationCheck("userns", nil, []string{"network", "memory"}) })
		t.pass(time.Minute)
		last := now()
		update(t.T, s, func(tx *Tx) error { return tx.RecordIsolationCheck("gvisor", nil, []string{"memory"}) })
		h := machine(t.T, s)
		same(t.T, "what failed", h.IsolationFailures, []string{"memory"})
		same(t.T, "the last check", h.IsolationCheckedAt, last)
		same(t.T, "what it was of", h.CheckedIsolationMode, "gvisor")
		same(t.T, "since when it fails", h.IsolationFailingSince, failed)

		update(t.T, s, func(tx *Tx) error { return tx.RecordIsolationCheck("gvisor", nil, nil) })
		if h := machine(t.T, s); len(h.IsolationFailures) > 0 || !h.IsolationFailingSince.IsZero() {
			t.Errorf("a check that passed leaves %v since %s", h.IsolationFailures, h.IsolationFailingSince)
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
			state AdmissionState
			code  string
			since time.Duration // after the first step, each of which is a minute later
		}{
			{"it closes before it ever opened", closes("disk_unmeasured", "no measure yet"), AdmissionClosed, "disk_unmeasured", 0},
			{"the same with another message", closes("disk_unmeasured", "the disk left"), AdmissionClosed, "disk_unmeasured", 0},
			{"another reason", closes("disk_low", "10 GiB are free"), AdmissionClosed, "disk_low", 2 * time.Minute},
			{"it opens", (*Tx).OpenAdmission, AdmissionOpen, "", 3 * time.Minute},
			{"it is still open", (*Tx).OpenAdmission, AdmissionOpen, "", 3 * time.Minute},
			{"the former reason comes back", closes("disk_low", "9 GiB are free"), AdmissionClosed, "disk_low", 5 * time.Minute},
		} {
			update(t.T, s, step.do)
			a := machine(t.T, s).Admission
			if a.State == AdmissionOpen && a.Message != "" {
				t.Errorf("%s: it is open, and the message is %q", step.name, a.Message)
			}
			if a.State != step.state || a.Code != step.code || a.ChangedAt.Sub(start.Truncate(time.Millisecond)) != step.since {
				t.Errorf("%s: it is %s with the code %q since %s; want %s, %q and %s", step.name,
					a.State, a.Code, a.ChangedAt.Sub(start), step.state, step.code, step.since)
			}
			t.pass(time.Minute)
		}
		same(t.T, "the message", machine(t.T, s).Admission.Message, "9 GiB are free")
	})
}

// TestSinceWhenAControllerIsHeard with no gap, and since when none of those that came one after the other
// judged the machine. A silence begins both anew, and so does a clock that somebody set: what the store
// says of before may have ended.
func TestSinceWhenAControllerIsHeard(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		start, starts, judges := now(), (*Tx).RecordControllerStarted, (*Tx).RecordStarted
		set := func(by time.Duration) func(*Tx) error {
			return func(tx *Tx) error { tx.now = tx.now.Add(by); return tx.RecordHeartbeat(LoopCount, "") }
		}
		for _, step := range []struct {
			at              int // the minute, as those that follow
			do              func(*Tx) error
			heard, starting int // or none
		}{
			{1, starts, 1, 1}, {4, beats(LoopDisk, ""), 1, 1}, {7, starts, 7, 1}, {8, judges, 7, none},
			{10, beats(LoopCount, ""), 7, none}, {13, beats(LoopDisk, "it fails"), 7, none}, {17, starts, 17, 17},
			{21, starts, 21, 21}, {25, beats(LoopDisk, ""), 25, 25}, {26, judges, 25, none}, {30, beats(LoopDisk, ""), 30, none},
			{31, set(-6 * time.Minute), 25, none}, {32, set(2 * time.Hour), 152, none}, {33, beats(LoopDisk, ""), 33, none},
			// One that lasted ten minutes is of no series, and one that lasted nine is.
			{34, starts, 34, 34}, {37, beats(LoopDisk, ""), 34, 34}, {40, beats(LoopDisk, ""), 34, 34}, {43, beats(LoopDisk, ""), 34, 34},
			{44, beats(LoopDisk, ""), 34, 34}, {45, starts, 45, 45}, {48, beats(LoopDisk, ""), 45, 45}, {51, beats(LoopDisk, ""), 45, 45},
			{54, beats(LoopDisk, ""), 45, 45}, {55, starts, 55, 45},
		} {
			minute := func(n int) (at time.Time) {
				if n != none {
					at = start.Add(time.Duration(n) * time.Minute)
				}
				return at
			}
			t.pass(time.Until(minute(step.at)))
			update(t.T, s, step.do)
			if h := machine(t.T, s); !h.ControllerHeardSince.Equal(minute(step.heard)) || !h.StartingSince.Equal(minute(step.starting)) {
				t.Errorf("at the minute %d a controller is heard since %s, and none judges since %s; want the minutes %d and %d",
					step.at, h.ControllerHeardSince, h.StartingSince, step.heard, step.starting)
			}
		}
	})
}

const none = -1

func closes(code, message string) func(*Tx) error {
	return func(tx *Tx) error { return tx.CloseAdmission(code, message) }
}

func TestAnUnservedTargetIsToldSinceWhen(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		unserved := func(url, runnerGroup, code, message string, since time.Time) UnservedTarget {
			return UnservedTarget{url, runnerGroup, ErrorInfo{code, message, since}}
		}
		keeps := func(targets ...UnservedTarget) {
			t.Helper()
			update(t.T, s, func(tx *Tx) error { return tx.RecordUnservedTargets(targets) })
			same(t.T, "the targets", machine(t.T, s).UnservedTargets, append([]UnservedTarget{}, targets...))
		}
		const app, site = "https://github.com/example/app", "https://github.com/example"
		first := now()
		keeps(unserved(app, "", "credential_refused", "GitHub answered 401", first),
			unserved(site, "builders", "runner_group_missing", "there is none", first))
		t.pass(time.Minute + time.Microsecond) // a moment is in whole milliseconds here too
		second := now()
		keeps(unserved(site, "builders", "credential_refused", "GitHub answered 401", second), // another code
			unserved(site, "testers", "runner_group_missing", "there is none", second), // another target
			unserved(app, "", "credential_refused", "GitHub answered 403", first))      // the same goes on
		t.pass(time.Minute)
		keeps(unserved(app, "", "credential_refused", "GitHub answered 403", first))
		keeps()
		t.pass(time.Minute)
		again := now()
		keeps(unserved(app, "", "credential_refused", "GitHub answered 403", again), // it was served meanwhile
			unserved(site, "builders", "runner_group_missing", "", again))

		// The capitals of an address and of a group say nothing.
		t.pass(time.Minute)
		keeps(unserved("https://github.com/Example/App", "", "credential_refused", "GitHub answered 403", again),
			unserved(site, "Builders", "runner_group_missing", "", again))
		update(t.T, s, func(tx *Tx) error { // the change goes on
			if tx.RecordUnservedTargets([]UnservedTarget{unserved(app, "", "credential_refused", "", again), unserved(site, "", "unreachable", "", again),
				unserved("https://github.com/example/APP", "", "unreachable", "", again)}) == nil {
				t.Error("one of them is there twice")
			}
			return nil
		})
		same(t.T, "how many there are after that", len(machine(t.T, s).UnservedTargets), 2)

		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error {
			return tx.RecordUnservedTargets([]UnservedTarget{unserved(site, "", "credential_refused", "", first)})
		})
		same(t.T, "the moment, which its writer does not give", machine(t.T, s).UnservedTargets[0].Since, now())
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
		update(t, s, func(tx *Tx) error { return tx.RecordDisksError(test.text) })
		update(t, s, closes("code", test.text))
		update(t, s, func(tx *Tx) error {
			return tx.RecordUnservedTargets([]UnservedTarget{{ErrorInfo: ErrorInfo{Code: "code", Message: test.text}}})
		})
		h := machine(t, s)
		for where, got := range map[string]string{
			"disks": h.DisksError, "admission": h.Admission.Message, "targets": h.UnservedTargets[0].Message} {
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
			"disks_json":      `[{"holds":["images","volumes"],"freeBytes":90000000000},{"holds":["state"],"freeBytes":1073741824}]`,
			"host_cidrs_json": `["10.0.0.0/24","192.168.1.0/24"]`,
			"engine_json": `{"id":"one","name":"docker","version":"29.10.2","architecture":"arm64","liveRestore":true,` +
				`"capacity":{"nanoCPUs":8000000000,"memoryBytes":25000000000,"swapBytes":1073741824},"swapError":""}`,
			"isolation_unheard_json":  `["udp over IPv6"]`,
			"isolation_failures_json": `["memory"]`,
			"unserved_targets_json":   `[{"url":"https://github.com/example","runnerGroup":"","code":"credential_refused","message":"","since":"2000-01-01T00:00:00Z"}]`,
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

// TestAFailureWithNoReasonIsRefused: in the row it would be the same as none, and so
// would an engine that leaves out what tells it from another. And a check that does not say of which isolation it was
// would be taken for one of another.
func TestAFailureWithNoReasonIsRefused(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	for name, do := range map[string]func(*Tx) error{
		"disks":     func(tx *Tx) error { return tx.RecordDisksError("") },
		"admission": closes("", "a message"),
		"targets": func(tx *Tx) error {
			return tx.RecordUnservedTargets([]UnservedTarget{{URL: "https://github.com/example"}})
		},
		"a check of no isolation": func(tx *Tx) error { return tx.RecordIsolationCheck("", nil, []string{"memory"}) },
		"an engine with no name":  func(tx *Tx) error { return tx.RecordEngine(Engine{ID: "one", Architecture: "arm64"}) },
		"an engine with no ID":    func(tx *Tx) error { return tx.RecordEngine(Engine{Name: "docker", Architecture: "arm64"}) },
		"an engine for nothing":   func(tx *Tx) error { return tx.RecordEngine(Engine{ID: "one", Name: "docker"}) },
	} {
		if err := s.Update(t.Context(), do); err == nil || code(err) != 0 {
			t.Errorf("%s: %v; want it refused before SQLite does", name, err)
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
			byHand(t, dir, "PRAGMA ignore_check_constraints = 1; UPDATE host SET engine_json = '"+text+"'")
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

// TestWhatCannotBeReadIsNotReplaced: the moments of the targets before would go
// with it, and nobody would know.
func TestWhatCannotBeReadIsNotReplaced(t *testing.T) {
	dir := t.TempDir()
	closed(t, enter(t, Open, dir))
	byHand(t, dir, `UPDATE host SET unserved_targets_json = '[{"url": "https://github.com/example", "team": "a"}]'`)
	s := enter(t, Open, dir)
	if err := s.Update(t.Context(), func(tx *Tx) error { return tx.RecordUnservedTargets(nil) }); err == nil {
		t.Error("a list with a field that nobody knows was replaced")
	}
}
