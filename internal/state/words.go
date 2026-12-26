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
	Name    string
	AskedAt time.Time // when a job last did, as far as GitHub told
}

// canonical gives the labels beside the name of a profile in the one order that
// they have here, each of them once and as it was first written.
func canonical(profile string, words []string) []string {
	others := slices.DeleteFunc(slices.Clone(words), func(word string) bool { return labels.Fold(word) == labels.Fold(profile) })
	slices.SortStableFunc(others, func(a, b string) int { return cmp.Compare(labels.Fold(a), labels.Fold(b)) })
	return slices.CompactFunc(others, func(a, b string) bool { return labels.Fold(a) == labels.Fold(b) })
}

// WordsAsked keeps by which labels a job asked for a set. It passes over a word
// that is none of them.
func (tx *Tx) WordsAsked(id int64, words []string) error {
	return tx.changeSet(id, func(row *sqlitedb.ScaleSet) error {
		s, err := setOf(*row)
		if err != nil {
			return err
		}
		asked := map[string]time.Time{}
		for _, label := range s.Labels {
			if slices.ContainsFunc(words, func(word string) bool { return labels.Fold(word) == labels.Fold(label.Name) }) {
				label.AskedAt = tx.now
			}
			if !label.AskedAt.IsZero() {
				asked[label.Name] = label.AskedAt
			}
		}
		row.AskedJSON, err = encode(asked)
		return err
	})
}
