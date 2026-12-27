// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"cmp"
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

// RecordRequestedLabels keeps which labels of a set a job requested. It passes over a
// word that is none of them.
func (tx *Tx) RecordRequestedLabels(id int64, words []string) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		s, err := scaleSetOf(*row)
		if err != nil {
			return err
		}
		requested := map[string]time.Time{}
		for _, label := range s.Labels {
			if slices.ContainsFunc(words, func(word string) bool { return labels.Fold(word) == labels.Fold(label.Name) }) {
				label.LastRequestedAt = tx.now
			}
			if !label.LastRequestedAt.IsZero() {
				requested[label.Name] = label.LastRequestedAt
			}
		}
		row.LabelsLastRequestedAtJSON, err = encode(requested)
		return err
	})
}
