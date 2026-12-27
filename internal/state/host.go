// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"net/netip"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// Host is what is known of the machine. A time that is zero is of what has not
// happened yet, and a failure stays beside what was known before it.
type Host struct {
	Disks           []Disk // of the last measure that succeeded, at DisksMeasuredAt
	DisksMeasuredAt time.Time
	DisksError      string // why the measures after it failed, the first at DisksErrorSince
	DisksErrorSince time.Time

	HostCIDRs          []netip.Prefix // the machine's own networks, which no job may reach
	HostCIDRsAppliedAt time.Time      // when the policy of every job last had them all

	Engine Engine // with no name, and with a capacity of 0, until it was first seen

	IsolationCheckedAt    time.Time // the last check of the machine, passed or not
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
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	LiveRestore bool      `json:"liveRestore"` // the jobs go on when the engine itself starts again
	Capacity    Resources `json:"capacity"`
}

// Resources is what a machine has, or what is taken of it. A processor is counted
// in billionths, as Docker does, and the rest in bytes.
type Resources struct {
	NanoCPUs    int64 `json:"nanoCPUs"`
	MemoryBytes int64 `json:"memoryBytes"`
	SwapBytes   int64 `json:"swapBytes"`
}

// Admission says whether a new job may start. When it is open it has no code, and
// ChangedAt is when it opened. When it is closed, ChangedAt is of its code alone, so
// it is not when the last job could start if another code went before. It is closed
// until it is first judged.
type Admission struct {
	Open          bool
	Code, Message string // why it is closed
	ChangedAt     time.Time
}

// UnservedTarget is an address of the configuration, with a runner group, for which
// there is no scale set, and why. Nothing else in the store knows of it.
type UnservedTarget struct {
	URL         string `json:"url"`
	RunnerGroup string `json:"runnerGroup"` // its name, or none
	ErrorInfo
}

// Host gives what is known of the machine.
func (v *View) Host() (Host, error) {
	row, err := v.q.Host(v.ctx)
	if err != nil {
		return Host{}, err
	}
	h := Host{
		DisksMeasuredAt:       moment(row.DisksMeasuredAt),
		DisksError:            row.DisksError,
		DisksErrorSince:       moment(row.DisksErrorSince),
		HostCIDRsAppliedAt:    moment(row.HostCIDRsAppliedAt),
		IsolationCheckedAt:    moment(row.IsolationCheckedAt),
		IsolationFailingSince: moment(row.IsolationFailingSince),
		Admission:             admission(row),
	}
	if err := errors.Join(
		decode("disks_json", row.DisksJSON, &h.Disks),
		decode("host_cidrs_json", row.HostCIDRsJSON, &h.HostCIDRs),
		decode("engine_json", row.EngineJSON, &h.Engine),
		decode("isolation_failures_json", row.IsolationFailuresJSON, &h.IsolationFailures),
		decode("unserved_targets_json", row.UnservedTargetsJSON, &h.UnservedTargets),
	); err != nil {
		return Host{}, err
	}
	return h, nil
}

func admission(row sqlitedb.Host) Admission {
	return Admission{
		Open: row.AdmissionCode == "" && row.AdmissionChangedAt != 0,
		Code: row.AdmissionCode, Message: row.AdmissionMessage, ChangedAt: moment(row.AdmissionChangedAt),
	}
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

// RecordEngine keeps what the engine says of itself.
func (tx *Tx) RecordEngine(engine Engine) error {
	text, err := encode(engine)
	if err != nil {
		return err
	}
	return tx.q.SetEngine(tx.ctx, text)
}

// RecordIsolationCheck keeps how a check of the machine ended: what failed in it, or
// nothing when it passed.
func (tx *Tx) RecordIsolationCheck(failures []string) error {
	text, err := encode(failures)
	if err != nil {
		return err
	}
	check := sqlitedb.SetIsolationCheckParams{IsolationCheckedAt: stamp(tx.now), IsolationFailuresJSON: text}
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

// OpenAdmission lets new jobs start.
func (tx *Tx) OpenAdmission() error {
	row, err := tx.q.Host(tx.ctx)
	if err != nil {
		return err
	}
	if admission(row).Open {
		return nil // since the moment that it has
	}
	return tx.q.SetAdmission(tx.ctx, sqlitedb.SetAdmissionParams{AdmissionChangedAt: stamp(tx.now)})
}

// CloseAdmission lets no new job start, and says why.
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
		AdmissionCode: info.Code, AdmissionMessage: info.Message, AdmissionChangedAt: stamp(info.Since)})
}

// RecordUnservedTargets keeps the whole list of them, in the place of the one before,
// so one that is not in it is served by now, has a scale set whose row says why it is
// not, or is out of the configuration.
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
		var former ErrorInfo
		for _, b := range before {
			if b.URL == t.URL && b.RunnerGroup == t.RunnerGroup {
				former = b.ErrorInfo
			}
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
