// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"slices"

	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// configInvalid is the code of a set whose profile takes no job on this machine for what the
// configuration says of it: it can never run there, a file of it is wrong, or no job works with what it
// gives. The machine serves the others, so the configuration is not refused for it.
const configInvalid = "config_invalid"

// judge keeps in the row of a set why its profile takes no job here, or that it does, and gives that
// reason when it is another one than the last. What it finds in the row may be of a controller before
// this one, and holds until this one knows better. One change of a set goes on at a time, beside the
// calls, and what the store refuses is found again when the set is next served. The lock is held.
func (s *servings) judge(one *serving, unfit error) (news error) {
	var info scalesets.ErrorInfo
	if unfit != nil {
		info = scalesets.ErrorInfo{Code: configInvalid, Message: unfit.Error()}
	}
	if info.Message != one.unfit {
		one.unfit, news = info.Message, unfit
	}
	if one.writes || !lacks(one.row.ErrorInfo, info) {
		return news
	}
	one.writes = true
	s.many.Go(func() {
		err := s.note(one.id, info)
		s.tells(&s.refused, "which profiles take no job here", err)
		s.mu.Lock()
		defer s.mu.Unlock()
		one.writes = false
	})
	return news
}

// lacks says whether a row has to be changed. It has one error, and one that somebody else found
// stays until he takes it away.
func lacks(row, info scalesets.ErrorInfo) bool {
	switch row.Code {
	case "":
		return info.Code != ""
	case configInvalid:
		return info.Code == "" || row.Message != state.Kept(info.Message)
	default:
		return false
	}
}

// note changes the row as it is by now: since it was read, whoever keeps the sets may have found
// something, or may have retired it.
func (s *servings) note(id int64, info scalesets.ErrorInfo) error {
	return s.Book.Store.Update(s.inside, func(tx *state.Tx) error {
		all, err := tx.ScaleSets()
		if err != nil {
			return err
		}
		i := slices.IndexFunc(all, func(r state.ScaleSet) bool { return r.ID == id })
		if i < 0 || all[i].State != state.ScaleSetServing || !lacks(scalesets.ErrorInfo(all[i].ErrorInfo), info) {
			return nil
		}
		if info.Code == "" {
			return tx.ClearScaleSetError(id)
		}
		return tx.SetScaleSetError(id, info.Code, info.Message)
	})
}
