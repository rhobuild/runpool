// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// Label is a word by which jobs ask for a set.
type Label struct {
	Name            string
	LastRequestedAt time.Time // when a job last did, as far as GitHub told
}

// canonical gives the labels beside the name of a profile in the one order that
// they have here, each of them once and as it was first written.
func canonical(profile string, words []string) []string {
	others := slices.DeleteFunc(slices.Clone(words), func(word string) bool { return labels.Fold(word) == labels.Fold(profile) })
	slices.SortStableFunc(others, func(a, b string) int { return cmp.Compare(labels.Fold(a), labels.Fold(b)) })
	return slices.CompactFunc(others, func(a, b string) bool { return labels.Fold(a) == labels.Fold(b) })
}

// labelsOf gives the labels of a set in their order, the name of its profile first.
func labelsOf(row sqlitedb.ScaleSet) (all []Label, err error) {
	var others []string
	requested := map[string]time.Time{}
	if err := errors.Join(
		decode("additional_labels_json", row.AdditionalLabelsJSON, &others),
		decode("labels_last_requested_at_json", row.LabelsLastRequestedAtJSON, &requested),
	); err != nil {
		return nil, fmt.Errorf("the scale set %s: %w", row.Name, err)
	}
	for _, name := range append([]string{row.Profile}, others...) {
		all = append(all, Label{Name: name, LastRequestedAt: requested[name]})
	}
	return all, nil
}

// RecordRequestedLabels keeps which labels of a set a job requested, and when. The last
// request stays, since GitHub tells of a job again as it ends. With no moment, or with
// one that is to come, it was now. A word that is none of the labels is passed over.
func (tx *Tx) RecordRequestedLabels(id int64, words []string, at time.Time) error {
	if at = moment(stamp(at)); at.IsZero() || at.After(tx.now) {
		at = tx.now
	}
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		all, err := labelsOf(*row)
		if err != nil {
			return err
		}
		requested := map[string]time.Time{}
		for _, label := range all {
			if at.After(label.LastRequestedAt) && slices.ContainsFunc(words, func(word string) bool { return labels.Fold(word) == labels.Fold(label.Name) }) {
				label.LastRequestedAt = at
			}
			if !label.LastRequestedAt.IsZero() {
				requested[label.Name] = label.LastRequestedAt
			}
		}
		row.LabelsLastRequestedAtJSON, err = encode(requested)
		return err
	})
}
