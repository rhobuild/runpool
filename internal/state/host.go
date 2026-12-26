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
	Disks      []Disk // of the last measure that succeeded, at DisksAt
	DisksAt    time.Time
	DisksError string // why the measures after it failed, the first at DisksSince
	DisksSince time.Time

	Networks   []netip.Prefix // of the machine, which no job may reach
	NetworksAt time.Time      // when the policy of every job last had them all

	Engine Engine // with no name, and with sizes of 0, until it was first seen

	ProofAt     time.Time // of the last proof of the machine, passed or not
	ProofFailed []string  // what failed in it; none has passed since ProofSince
	ProofSince  time.Time

	Admission Admission
	Entries   []Entry
}

// Disk is one file system and what lives on it.
type Disk struct {
	Holds []string `json:"holds"`
	Free  int64    `json:"free"` // bytes
}

// Engine is what runs the containers, as it says of itself.
type Engine struct {
	Name               string `json:"name"`
	Version            string `json:"version"`
	JobsOutliveRestart bool   `json:"jobsOutliveRestart"` // when the engine itself starts again
	Size               Size   `json:"size"`
}

// Size is what a machine has, or what is taken of it. A processor is counted in
// billionths, as Docker does, and the rest in bytes.
type Size struct {
	CPU    int64 `json:"cpu"`
	Memory int64 `json:"memory"`
	Swap   int64 `json:"swap"`
}

// Admission says whether a new job may start. When it is open its trouble has
// no code, and Since is when it opened. When it is closed, Since is of its code
// alone, so it is not when the last job could start if another code went before.
// It is closed until it is first judged.
type Admission struct {
	Open bool
	Trouble
}

// Entry is one of the configuration that is closed before it has a scale set,
// so that nothing else in the store knows of it.
type Entry struct {
	URL   string `json:"url"`
	Group string `json:"group"` // the runner group, or none
	Trouble
}

// Host gives what is known of the machine.
func (v *View) Host() (Host, error) {
	row, err := v.q.Host(v.ctx)
	if err != nil {
		return Host{}, err
	}
	h := Host{
		DisksAt:    moment(row.DisksAt),
		DisksError: row.DisksError,
		DisksSince: moment(row.DisksSince),
		NetworksAt: moment(row.NetworksAt),
		ProofAt:    moment(row.ProofAt),
		ProofSince: moment(row.ProofSince),
		Admission:  admission(row),
	}
	if err := errors.Join(
		decode("disks_json", row.DisksJSON, &h.Disks),
		decode("networks_json", row.NetworksJSON, &h.Networks),
		decode("engine_json", row.EngineJSON, &h.Engine),
		decode("proof_failed_json", row.ProofFailedJSON, &h.ProofFailed),
		decode("entries_json", row.EntriesJSON, &h.Entries),
	); err != nil {
		return Host{}, err
	}
	return h, nil
}

func admission(row sqlitedb.Host) Admission {
	return Admission{
		Open:    row.AdmissionCode == "" && row.AdmissionSince != 0,
		Trouble: Trouble{Code: row.AdmissionCode, Text: row.AdmissionText, Since: moment(row.AdmissionSince)},
	}
}

// DisksMeasured keeps a whole measure, and ends the failure of the ones before.
func (tx *Tx) DisksMeasured(disks []Disk) error {
	text, err := encode(disks)
	if err != nil {
		return err
	}
	return tx.q.SetDisks(tx.ctx, sqlitedb.SetDisksParams{DisksJSON: text, DisksAt: stamp(tx.now)})
}

// DisksUnmeasured says why a measure failed. The last one that succeeded stays
// with its moment, by which its reader knows how old it is.
func (tx *Tx) DisksUnmeasured(why string) error {
	if why == "" {
		return errors.New("a measure that failed gives no reason, so nobody could tell it from a good one")
	}
	row, err := tx.q.Host(tx.ctx)
	if err != nil {
		return err
	}
	return tx.q.SetDisks(tx.ctx, sqlitedb.SetDisksParams{
		DisksJSON: row.DisksJSON, DisksAt: row.DisksAt,
		DisksError: cut(why), DisksSince: tx.since(row.DisksSince)})
}

// NetworksProven keeps the networks of the machine, once the policy of every job
// has them all.
func (tx *Tx) NetworksProven(networks []netip.Prefix) error {
	text, err := encode(networks)
	if err != nil {
		return err
	}
	return tx.q.SetNetworks(tx.ctx, sqlitedb.SetNetworksParams{NetworksJSON: text, NetworksAt: stamp(tx.now)})
}

// EngineSeen keeps what the engine says of itself.
func (tx *Tx) EngineSeen(engine Engine) error {
	text, err := encode(engine)
	if err != nil {
		return err
	}
	return tx.q.SetEngine(tx.ctx, text)
}

// Proved keeps the end of a proof of the machine: what failed in it, or nothing
// when it passed.
func (tx *Tx) Proved(failed []string) error {
	text, err := encode(failed)
	if err != nil {
		return err
	}
	proof := sqlitedb.SetProofParams{ProofAt: stamp(tx.now), ProofFailedJSON: text}
	if len(failed) > 0 {
		row, err := tx.q.Host(tx.ctx)
		if err != nil {
			return err
		}
		proof.ProofSince = tx.since(row.ProofSince)
	}
	return tx.q.SetProof(tx.ctx, proof)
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
	return tx.q.SetAdmission(tx.ctx, sqlitedb.SetAdmissionParams{AdmissionSince: stamp(tx.now)})
}

// CloseAdmission lets no new job start, and says why.
func (tx *Tx) CloseAdmission(code, text string) error {
	row, err := tx.q.Host(tx.ctx)
	if err != nil {
		return err
	}
	t, err := Trouble{Code: code, Text: text}.after(admission(row).Trouble, tx.now)
	if err != nil {
		return err
	}
	return tx.q.SetAdmission(tx.ctx, sqlitedb.SetAdmissionParams{
		AdmissionCode: t.Code, AdmissionText: t.Text, AdmissionSince: stamp(t.Since)})
}

// EntriesClosed keeps the whole list of them, in the place of the one before, so
// an entry that is not in it has opened or has a scale set by now.
func (tx *Tx) EntriesClosed(entries []Entry) error {
	row, err := tx.q.Host(tx.ctx)
	if err != nil {
		return err
	}
	var before []Entry
	if err := decode("entries_json", row.EntriesJSON, &before); err != nil {
		return err
	}
	kept := make([]Entry, len(entries))
	for i, e := range entries {
		var former Trouble
		for _, b := range before {
			if b.URL == e.URL && b.Group == e.Group {
				former = b.Trouble
			}
		}
		if e.Trouble, err = e.after(former, tx.now); err != nil {
			return err
		}
		kept[i] = e
	}
	text, err := encode(kept)
	if err != nil {
		return err
	}
	return tx.q.SetEntries(tx.ctx, text)
}
