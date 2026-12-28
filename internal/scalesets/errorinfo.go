// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/runners"
)

// Why a set or a target is not as it is wanted, for a program that reads the state.
const (
	credentialRefused = "credential_refused"
	groupMissing      = "runner_group_missing"
	setRefused        = "scale_set_refused" // GitHub refused to make the set, or made it otherwise than asked
	setOrphaned       = "scale_set_orphaned"
	githubFailing     = "github_failing"
)

var (
	errUnusable = errors.New("the credential cannot be used")
	// errResting is of one by which nothing is asked for a time.
	errResting = errors.New("GitHub asked to wait, by this credential")
)

// errorInfoOf gives an error its code, which is another one when it is of the credential. GitHub
// says that an address is not there also when a credential may not see it.
func errorInfoOf(err error, other string) ErrorInfo {
	if err == nil {
		return ErrorInfo{}
	}
	info := ErrorInfo{Code: other, Message: err.Error()}
	_, rests := errors.AsType[*runners.Limited](err)
	failure, failed := errors.AsType[*Failure](err)
	if errors.Is(err, errUnusable) || failed && !rests && slices.Contains([]int{401, 403, 404}, failure.Status) {
		info.Code = credentialRefused
	}
	return info
}

// note keeps what is wrong with a set, or that nothing is any more. One that failed has its own
// reason. What another part of the program said stays too, but for a set that is retiring, which
// is ended by the time of what is said here.
func (k *Keeper) note(ctx context.Context, r Row, info ErrorInfo) (err error) {
	ours := slices.Contains([]string{"", credentialRefused, groupMissing, githubFailing, setOrphaned}, r.ErrorInfo.Code)
	// The book may keep no more than the beginning of a long message.
	told := r.ErrorInfo.Code == info.Code && strings.HasPrefix(info.Message, r.ErrorInfo.Message)
	switch {
	case told, r.State == Failed, r.State != Retiring && !ours:
		return nil
	case info.Code == "":
		err = k.Book.ClearScaleSetError(ctx, r.ID)
	default:
		err = k.Book.SetScaleSetError(ctx, r.ID, info.Code, info.Message)
	}
	if err != nil {
		return fmt.Errorf("write down what is wrong with the scale set %s: %w", r.Name, err)
	}
	return nil
}

// tellUnserved keeps why a target is not served when it has no set whose row says it. It waits
// until GitHub was asked about every one, so that a restart does not begin their time again. An
// address with a group has one reason, though two entries may ask for it by two credentials: that
// of the first of them in the configuration that has one.
func (k *Keeper) tellUnserved(ctx context.Context, plan Plan) error {
	var inRow, unserved []UnservedTarget
	for _, l := range plan.Retire {
		for _, w := range l.After {
			if w.at(l.Target) {
				inRow = append(inRow, UnservedTarget{URL: w.Target.URL, RunnerGroup: w.RunnerGroup.Name})
			}
		}
	}
	if slices.ContainsFunc(k.pairs, func(p *pair) bool { return p.asked.IsZero() }) {
		return nil
	}
	for _, e := range k.Entries {
		for _, w := range k.pairOf(e).wanted {
			t := UnservedTarget{URL: w.Target.URL, RunnerGroup: w.RunnerGroup.Name, ErrorInfo: w.Unread}
			// What is not read has the group as its entry names it.
			if w.Unread.Code != "" && strings.EqualFold(t.RunnerGroup, e.RunnerGroup) &&
				!slices.ContainsFunc(inRow, t.is) && !slices.ContainsFunc(unserved, t.is) {
				unserved = append(unserved, t)
			}
		}
	}
	if k.wrote && slices.Equal(unserved, k.unserved) {
		return nil
	}
	if err := k.Book.RecordUnservedTargets(ctx, unserved); err != nil {
		return fmt.Errorf("write down the targets that no scale set serves: %w", err)
	}
	k.unserved, k.wrote = unserved, true
	return nil
}

// tell logs what fails of something, once for as long as it is the same.
func (k *Keeper) tell(about string, err error) {
	if err == nil {
		delete(k.told, about)
		return
	}
	if said := err.Error(); said != k.told[about] {
		k.told[about] = said
		k.Log.Warn("the scale sets are not as the configuration asks", "at", about, "error", err)
	}
}
