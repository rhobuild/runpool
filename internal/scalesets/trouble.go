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

// Why a set or an entry is not as it is wanted, for a program that reads the state.
const (
	credentialRefused = "credential_refused"
	groupMissing      = "runner_group_missing"
	setRefused        = "scale_set_refused"
	setLeft           = "scale_set_left"
	githubFailing     = "github_failing"
)

var (
	errUnusable = errors.New("the credential cannot be used")
	// errResting is of one by which nothing is asked for a time.
	errResting = errors.New("GitHub asked to wait, by this credential")
)

// troubleOf gives an error its code, which is another one when it is of the credential. GitHub
// says that an address is not there also when a credential may not see it.
func troubleOf(err error, other string) Trouble {
	if err == nil {
		return Trouble{}
	}
	t := Trouble{Code: other, Text: err.Error()}
	_, rests := errors.AsType[*runners.Limited](err)
	failure, failed := errors.AsType[*Failure](err)
	if errors.Is(err, errUnusable) || failed && !rests && slices.Contains([]int{401, 403, 404}, failure.Status) {
		t.Code = credentialRefused
	}
	return t
}

// note keeps what is wrong with a set, or that nothing is any more. A refused one has its own
// reason. What another part of the program said stays too, but for a set that leaves, which is
// ended by the time of what is said here.
func (k *Keeper) note(ctx context.Context, r Row, t Trouble) (err error) {
	ours := slices.Contains([]string{"", credentialRefused, groupMissing, githubFailing, setLeft}, r.Trouble.Code)
	// The book may keep no more than the beginning of a long text.
	told := r.Trouble.Code == t.Code && strings.HasPrefix(t.Text, r.Trouble.Text)
	switch {
	case told, r.State == Refused, r.State != Leaving && !ours:
		return nil
	case t.Code == "":
		err = k.Book.Mended(ctx, r.ID)
	default:
		err = k.Book.Trouble(ctx, r.ID, t.Code, t.Text)
	}
	if err != nil {
		return fmt.Errorf("write down what is wrong with the scale set %s: %w", r.Name, err)
	}
	return nil
}

// tellClosed keeps why an entry serves nobody when it has no set whose row says it. It waits
// until GitHub was asked about every one, so that a restart does not begin their time again.
func (k *Keeper) tellClosed(ctx context.Context, plan Plan) error {
	type entry struct{ url, group string }
	inRow := map[entry]bool{}
	for _, l := range plan.Retire {
		for _, w := range l.After {
			if w.at(l.Place) {
				inRow[entry{w.Place.URL, w.Group.Name}] = true
			}
		}
	}
	var closed []Closed
	for _, t := range k.targets {
		if t.asked.IsZero() {
			return nil
		}
		for _, w := range t.wanted {
			c := Closed{URL: w.Place.URL, Group: w.Group.Name, Trouble: w.Unread}
			if w.Unread.Code != "" && !inRow[entry{c.URL, c.Group}] && !slices.Contains(closed, c) {
				closed = append(closed, c)
			}
		}
	}
	if k.wrote && slices.Equal(closed, k.closed) {
		return nil
	}
	if err := k.Book.Closed(ctx, closed); err != nil {
		return fmt.Errorf("write down the entries that are closed: %w", err)
	}
	k.closed, k.wrote = closed, true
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
