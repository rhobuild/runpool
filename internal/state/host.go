// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// Host is what is known of the machine. A time that is zero is of what has not
// happened yet, and a failure stays beside what was known before it.
type Host struct {
	// ControllerHeardSince is since when the controller that has the instance, or the last one that
	// had it, writes here with no gap. What is older here may have ended since, and nobody wrote it.
	ControllerHeardSince time.Time
	// StartingSince is when the first controller began, of those that came one after the other and
	// ended before Lasting, and none said whether the machine takes jobs. It is zero once one has.
	StartingSince time.Time

	Disks           []Disk // of the last measure that succeeded, at DisksMeasuredAt
	DisksMeasuredAt time.Time
	DisksError      string // why the measures after it failed, the first at DisksErrorSince
	DisksErrorSince time.Time

	HostCIDRs          []netip.Prefix // the machine's own networks, closed to each job but for what the file opens to it
	HostCIDRsAppliedAt time.Time      // when the policy of every job last had them all

	Engine Engine // with no name, and with a capacity of 0, until it was first seen

	CheckedIsolationMode  string    // under which isolation the last check of the machine ran
	IsolationCheckedAt    time.Time // when that was, passed or not
	IsolationUnheard      []string  // by which ways the machine heard no container at all
	IsolationFailures     []string  // what failed in it; none has passed since IsolationFailingSince
	IsolationFailingSince time.Time

	Admission       Admission
	UnservedTargets []UnservedTarget
}

// Disk is one file system and what lives on it.
type Disk struct {
	Holds     []string `json:"holds"`
	FreeBytes int64    `json:"freeBytes"`
}

// Engine is what runs the containers, as it says of itself.
type Engine struct {
	ID           string    `json:"id"` // the same after a restart, and another one on another machine
	Name         string    `json:"name"`
	Version      string    `json:"version"`
	Architecture string    `json:"architecture"` // in the words of Go
	LiveRestore  bool      `json:"liveRestore"`  // the jobs go on when the engine itself starts again
	Capacity     Resources `json:"capacity"`
	SwapError    string    `json:"swapError"` // why nobody could read the swap, which is 0 in Capacity then
}

// Resources is what a machine has, or what is taken of it. A processor is counted
// in billionths, as Docker does, and the rest in bytes.
type Resources struct {
	NanoCPUs    int64 `json:"nanoCPUs"`
	MemoryBytes int64 `json:"memoryBytes"`
	SwapBytes   int64 `json:"swapBytes"`
}

// Admission says whether a new runner may start. ChangedAt is when the state or the
// code last changed. So when it is closed that is not when the last runner could
// start, if another code went before.
type Admission struct {
	State         AdmissionState
	Code, Message string // why it is closed
	ChangedAt     time.Time
}

// AdmissionState is whether new runners may start.
type AdmissionState string

const (
	AdmissionUnknown AdmissionState = "unknown" // nothing has judged it yet, so none may
	AdmissionOpen    AdmissionState = "open"
	AdmissionClosed  AdmissionState = "closed"
)

// UnservedTarget is an address of the configuration, with a runner group, for which
// there is no scale set, and why. Nothing else in the store knows of it.
type UnservedTarget struct {
	URL         string `json:"url"`
	RunnerGroup string `json:"runnerGroup"` // its name, or none
	ErrorInfo
}

// is says whether two are of one address and runner group, whose names have any
// capitals.
func (t UnservedTarget) is(other UnservedTarget) bool {
	return strings.EqualFold(t.URL, other.URL) && strings.EqualFold(t.RunnerGroup, other.RunnerGroup)
}

// Host gives what is known of the machine.
func (v *View) Host() (Host, error) {
	row, err := v.q.Host(v.ctx)
	if err != nil {
		return Host{}, err
	}
	h := Host{
		ControllerHeardSince:  moment(row.ControllerHeardSince),
		StartingSince:         moment(row.StartingSince),
		DisksMeasuredAt:       moment(row.DisksMeasuredAt),
		DisksError:            row.DisksError,
		DisksErrorSince:       moment(row.DisksErrorSince),
		HostCIDRsAppliedAt:    moment(row.HostCIDRsAppliedAt),
		CheckedIsolationMode:  row.CheckedIsolationMode,
		IsolationCheckedAt:    moment(row.IsolationCheckedAt),
		IsolationFailingSince: moment(row.IsolationFailingSince),
		Admission: Admission{State: AdmissionState(row.AdmissionState), Code: row.AdmissionCode, Message: row.AdmissionMessage,
			ChangedAt: moment(row.AdmissionChangedAt)},
	}
	if err := errors.Join(
		decode("disks_json", row.DisksJSON, &h.Disks),
		decode("host_cidrs_json", row.HostCIDRsJSON, &h.HostCIDRs),
		decode("engine_json", row.EngineJSON, &h.Engine),
		decode("isolation_unheard_json", row.IsolationUnheardJSON, &h.IsolationUnheard),
		decode("isolation_failures_json", row.IsolationFailuresJSON, &h.IsolationFailures),
		decode("unserved_targets_json", row.UnservedTargetsJSON, &h.UnservedTargets),
	); err != nil {
		return Host{}, err
	}
	return h, nil
}

// Lasting is how long a controller goes on before the start of the next one is no more of a series, in
// which each ends before it gets anywhere. It may have waited all that time for what is no fault.
const Lasting = 10 * time.Minute

// RecordControllerStarted is of a controller that has its instance from now on.
func (tx *Tx) RecordControllerStarted() error {
	row, silent, lasted, err := tx.lastWords()
	if err != nil {
		return err
	}
	if silent || lasted {
		row.StartingSince = 0
	}
	return tx.q.SetControllerHeard(tx.ctx, sqlitedb.SetControllerHeardParams{
		ControllerHeardSince: stamp(tx.now), StartingSince: tx.since(row.StartingSince)})
}

// RecordStarted is of a controller that knows whether the machine takes jobs.
func (tx *Tx) RecordStarted() error {
	row, err := tx.q.Host(tx.ctx)
	if err != nil || row.StartingSince == 0 {
		return err
	}
	return tx.q.SetControllerHeard(tx.ctx, sqlitedb.SetControllerHeardParams{ControllerHeardSince: row.ControllerHeardSince})
}

// hear keeps that the controller writes now. After a silence, as when the machine slept, its word
// begins anew, and so does its start. So does a word that is ahead, since somebody set the clock back.
func (tx *Tx) hear() error {
	row, silent, _, err := tx.lastWords()
	if err != nil || !silent && row.ControllerHeardSince <= stamp(tx.now) {
		return err
	}
	if row.StartingSince != 0 {
		row.StartingSince = stamp(tx.now)
	}
	return tx.q.SetControllerHeard(tx.ctx, sqlitedb.SetControllerHeardParams{
		ControllerHeardSince: stamp(tx.now), StartingSince: row.StartingSince})
}

// lastWords says whether no controller wrote here for some time before now, and whether the last one
// lasted.
func (tx *Tx) lastWords() (row sqlitedb.Host, silent, lasted bool, err error) {
	row, noHost := tx.q.Host(tx.ctx)
	loops, noLoops := tx.q.Loops(tx.ctx)
	words := []int64{row.ControllerHeardSince}
	for _, one := range loops {
		words = append(words, one.LastHeartbeatAt)
	}
	near := func(at int64) bool { return tx.now.Sub(moment(at)).Abs() < Silence }
	late := func(at int64) bool { // One that is ahead is of a clock that was set back since.
		return at <= stamp(tx.now) && moment(at).Sub(moment(row.ControllerHeardSince)) >= Lasting
	}
	return row, !slices.ContainsFunc(words, near), slices.ContainsFunc(words, late), errors.Join(noHost, noLoops)
}

// RecordDisks keeps a whole measure, and ends the failure of the ones before.
func (tx *Tx) RecordDisks(disks []Disk) error {
	text, err := encode(disks)
	if err != nil {
		return err
	}
	return tx.q.SetDisks(tx.ctx, sqlitedb.SetDisksParams{DisksJSON: text, DisksMeasuredAt: stamp(tx.now)})
}

// RecordDisksError says why a measure failed. The last one that succeeded stays
// with its moment, by which its reader knows how old it is.
func (tx *Tx) RecordDisksError(why string) error {
	if why == "" {
		return errors.New("a measure that failed gives no reason, so nobody could tell it from a good one")
	}
	row, err := tx.q.Host(tx.ctx)
	if err != nil {
		return err
	}
	return tx.q.SetDisks(tx.ctx, sqlitedb.SetDisksParams{
		DisksJSON: row.DisksJSON, DisksMeasuredAt: row.DisksMeasuredAt,
		DisksError: cut(why), DisksErrorSince: tx.since(row.DisksErrorSince)})
}

// RecordHostCIDRs keeps the machine's own networks, once the policy of every job
// has them all.
func (tx *Tx) RecordHostCIDRs(cidrs []netip.Prefix) error {
	text, err := encode(cidrs)
	if err != nil {
		return err
	}
	return tx.q.SetHostCIDRs(tx.ctx, sqlitedb.SetHostCIDRsParams{HostCIDRsJSON: text, HostCIDRsAppliedAt: stamp(tx.now)})
}

// RecordEngine keeps what the engine says of itself. The images were pulled and checked with
// the one of before. When this is another one, or is for another architecture, they are
// retired: a check says nothing of another machine, where one digest may even name another
// image. Nor is it known who brought what this engine has by their names.
func (tx *Tx) RecordEngine(engine Engine) error {
	if engine.ID == "" || engine.Name == "" || engine.Architecture == "" {
		return fmt.Errorf("an engine leaves out its ID, its name or its architecture, so nobody could tell it from another one: %+v", engine)
	}
	row, err := tx.q.Host(tx.ctx)
	if err != nil {
		return err
	}
	var before Engine
	if err := decode("engine_json", row.EngineJSON, &before); err != nil {
		return err
	}
	if before.ID != engine.ID || before.Architecture != engine.Architecture {
		if err := tx.q.RetireImagesOfAnotherEngine(tx.ctx, stamp(tx.now)); err != nil {
			return err
		}
	}
	engine.SwapError = cut(engine.SwapError)
	text, err := encode(engine)
	if err != nil {
		return err
	}
	return tx.q.SetEngine(tx.ctx, text)
}

// RecordIsolationCheck keeps how a check of the machine ended, and under which isolation it
// ran: by which ways the machine heard no container at all, and what failed in it. Nothing did
// when it passed.
func (tx *Tx) RecordIsolationCheck(mode string, unheard, failures []string) error {
	if mode == "" {
		return errors.New("a check of the machine names no isolation, so nobody could tell whether it was of the one that is used")
	}
	silent, err := encode(unheard)
	if err != nil {
		return err
	}
	failed, err := encode(failures)
	if err != nil {
		return err
	}
	check := sqlitedb.SetIsolationCheckParams{CheckedIsolationMode: mode, IsolationCheckedAt: stamp(tx.now),
		IsolationUnheardJSON: silent, IsolationFailuresJSON: failed}
	if len(failures) > 0 {
		row, err := tx.q.Host(tx.ctx)
		if err != nil {
			return err
		}
		check.IsolationFailingSince = tx.since(row.IsolationFailingSince)
	}
	return tx.q.SetIsolationCheck(tx.ctx, check)
}

// since gives a failure its moment: that of the first one, if it goes on.
func (tx *Tx) since(first int64) int64 {
	if first != 0 {
		return first
	}
	return stamp(tx.now)
}

// OpenAdmission lets new runners start.
func (tx *Tx) OpenAdmission() error {
	row, err := tx.q.Host(tx.ctx)
	if err != nil {
		return err
	}
	if AdmissionState(row.AdmissionState) == AdmissionOpen {
		return nil // since the moment that it has
	}
	return tx.q.SetAdmission(tx.ctx, sqlitedb.SetAdmissionParams{AdmissionState: string(AdmissionOpen), AdmissionChangedAt: stamp(tx.now)})
}

// CloseAdmission lets no new runner start, and says why.
func (tx *Tx) CloseAdmission(code, message string) error {
	row, err := tx.q.Host(tx.ctx)
	if err != nil {
		return err
	}
	before := ErrorInfo{Code: row.AdmissionCode, Message: row.AdmissionMessage, Since: moment(row.AdmissionChangedAt)}
	info, err := ErrorInfo{Code: code, Message: message}.after(before, tx.now)
	if err != nil {
		return err
	}
	return tx.q.SetAdmission(tx.ctx, sqlitedb.SetAdmissionParams{
		AdmissionState: string(AdmissionClosed), AdmissionCode: info.Code, AdmissionMessage: info.Message, AdmissionChangedAt: stamp(info.Since)})
}

// RecordUnservedTargets keeps the whole list of them, in the place of the one before,
// so one that is not in it is served by now, has a scale set whose row says why it is
// not, or is out of the configuration. No two are of one address and runner group.
func (tx *Tx) RecordUnservedTargets(targets []UnservedTarget) error {
	row, err := tx.q.Host(tx.ctx)
	if err != nil {
		return err
	}
	var before []UnservedTarget
	if err := decode("unserved_targets_json", row.UnservedTargetsJSON, &before); err != nil {
		return err
	}
	kept := make([]UnservedTarget, len(targets))
	for i, t := range targets {
		if slices.ContainsFunc(targets[:i], t.is) {
			return fmt.Errorf("%s with the runner group %q is twice among the targets that are not served", t.URL, t.RunnerGroup)
		}
		var former ErrorInfo
		if j := slices.IndexFunc(before, t.is); j >= 0 {
			former = before[j].ErrorInfo
		}
		if t.ErrorInfo, err = t.after(former, tx.now); err != nil {
			return err
		}
		kept[i] = t
	}
	text, err := encode(kept)
	if err != nil {
		return err
	}
	return tx.q.SetUnservedTargets(tx.ctx, text)
}
