// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/causes"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

// Why a set or a target is not as it is wanted, for a program that reads the state.
const (
	CredentialRefused = "credential_refused"
	GroupMissing      = "runner_group_missing"
	SetRefused        = "scale_set_refused" // GitHub refused to make the set, or made it otherwise than asked
	SetOrphaned       = "scale_set_orphaned"
	GitHubFailing     = "github_failing"
	PublicRepository  = "public_repository" // anybody could send it a job, and no entry accepts that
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
		info.Code = CredentialRefused
	}
	return info
}

// takes says whether a row takes what is found wrong here. One that failed has its own reason.
// What another part of the program said stays too, but for a set that is retiring, which is ended
// by the time of what is said here.
func (r Row) takes() bool {
	ours := slices.Contains([]string{"", CredentialRefused, GroupMissing, GitHubFailing, SetOrphaned, PublicRepository}, r.ErrorInfo.Code)
	return r.State == Retiring || r.State != Failed && ours
}

// note keeps what is wrong with a set, or that nothing is any more.
func (k *Keeper) note(ctx context.Context, r Row, info ErrorInfo) (err error) {
	info = r.says(info)
	told := r.ErrorInfo.Code == info.Code && r.ErrorInfo.Message == k.Book.Kept(info.Message)
	switch {
	case told, !r.takes():
		return nil
	case info.Code == "":
		err = k.Book.ClearScaleSetError(ctx, r.ID)
	default:
		err = k.Book.SetScaleSetError(ctx, r.ID, info.Code, info.Message)
	}
	if err != nil {
		return unsaid{fmt.Errorf("write down what is wrong with the scale set %s: %w", r.Name, err)}
	}
	return nil
}

// tellUnserved keeps why a target is not served when it has no set whose row says it. It waits
// until GitHub was asked about every one, so that a restart does not begin their time again. An
// address with a group has one reason, though two entries may ask for it by two credentials: that
// of the first of them in the configuration that has one.
func (k *Keeper) tellUnserved(ctx context.Context, plan Plan, wanted []Wanted) error {
	var inRow, unserved []UnservedTarget
	for _, l := range plan.Retire {
		if w, is := l.unread(); is && l.takes() {
			inRow = append(inRow, UnservedTarget{URL: w.Target.URL, RunnerGroup: w.RunnerGroup.Name})
		}
	}
	if slices.ContainsFunc(k.pairs, func(p *pair) bool { return p.asked.IsZero() }) {
		return nil
	}
	refused := plan.refused()
	for _, e := range k.Entries {
		for _, w := range k.pairOf(e).wanted {
			t := UnservedTarget{URL: w.Target.URL, RunnerGroup: e.RunnerGroup, ErrorInfo: w.Unread}
			// What is not read has the group as its entry names it.
			of := strings.EqualFold(w.RunnerGroup.Name, e.RunnerGroup)
			if first, _ := w.First(wanted); first.Refused() {
				t.ErrorInfo = first.Refusal()
				of = e.names(w.RunnerGroup) && !slices.ContainsFunc(refused, func(r Row) bool { return r.takes() && w.reaches(r) })
			}
			if i := slices.IndexFunc(k.unserved, t.is); i >= 0 && t.Code == GitHubFailing && k.unserved[i].Code == PublicRepository {
				t = k.unserved[i] // An answer that does not come opens nothing.
			}
			if of && t.Code != "" && !slices.ContainsFunc(inRow, t.is) && !slices.ContainsFunc(unserved, t.is) {
				unserved = append(unserved, t)
			}
		}
	}
	if k.wrote && slices.Equal(unserved, k.unserved) {
		return nil
	}
	if err := k.Book.RecordUnservedTargets(ctx, unserved); err != nil {
		return unsaid{fmt.Errorf("write down the targets that no scale set serves: %w", err)}
	}
	k.unserved, k.wrote = unserved, true
	return nil
}

// tellDoubles logs once the addresses that turn out to be of one target and ask for the same set in two
// ways, since only the first of them has what it asks for, as Compare says. It is no failure: the set
// serves.
func (k *Keeper) tellDoubles(wanted []Wanted) {
	for _, w := range wanted {
		if of, otherwise := w.First(wanted); otherwise {
			// Both are named, since a third one may share a set with each of the two before it.
			both := w.Target.URL + " and " + of.Target.URL
			if !k.doubles[both] {
				k.Log.Warn("two addresses are of one target, and what the entry of the second says of the credential, the cache volume and public repositories holds for both", "at", both)
			}
			k.doubles[both] = true
		}
	}
}

// unsaid is of what no row can say: the book did not take something, or gives a set no name that is
// free. What GitHub fails with is written in the row that it is about.
type unsaid struct{ error }

func (u unsaid) Unwrap() error { return u.error }

// tell logs what fails of something, once for as long as it is the same.
func (k *Keeper) tell(about string, err error) {
	delete(k.unsaid, about)
	if lost, is := errors.AsType[unsaid](err); is {
		k.unsaid[about] = lost
	}
	if err == nil {
		delete(k.told, about)
		return
	}
	if said := err.Error(); said != k.told[about] {
		k.told[about] = said
		k.Log.Warn("the scale sets are not as the configuration asks", append(logged(err), "at", about)...)
	}
}

// logged is an error for the log, with GitHub's ids of the calls that it is of. They are not in its
// text, since the same failure has others each time.
func logged(err error) []any {
	requests := Requests(err)
	if len(requests) == 0 {
		return []any{"error", err}
	}
	return []any{"error", err, "requests", requests}
}

// Requests gives GitHub's ids of the calls that an error is of, for its support.
func Requests(err error) (ids []string) {
	for _, failure := range causes.All[*Failure](err) {
		if failure.Request != "" {
			ids = append(ids, failure.Request)
		}
	}
	return ids
}
