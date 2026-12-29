// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/labels"
)

// Refused says whether a set gets no jobs because anybody could send them: a pull request from a fork
// chooses its own runs-on, so in a public repository a stranger says what runs on this machine.
func (w Wanted) Refused() bool { return w.RunnerGroup.Public && !w.AcceptsPublic }

// Refusal says why a set is refused.
func (w Wanted) Refusal() ErrorInfo {
	what := "the repository is public"
	if w.Target.Scope != address.Repository {
		what = fmt.Sprintf("the runner group %q lets in public repositories", w.RunnerGroup.Name)
	}
	return ErrorInfo{Code: PublicRepository, Message: what + ", so anybody could run what he likes on this machine by a pull request"}
}

// says gives what the row of a set tells of all that is wrong. A set that is refused gets no jobs whether
// GitHub answers or not, and why comes before a failure that passes.
func (r Row) says(info ErrorInfo) ErrorInfo {
	if r.State != Retiring && r.Refused() && (info.Code == "" || info.Code == GitHubFailing) {
		return r.Refusal()
	}
	return info
}

// accepts says whether a set that goes may have the jobs of public repositories meanwhile: when each one that is
// wanted of its runner group accepts them, since its own entry may be any of those.
func (l Retirement) accepts(wanted []Wanted) bool {
	reaches := func(w Wanted) bool { return w.reaches(l.Row) }
	refuses := func(w Wanted) bool { return reaches(w) && !w.AcceptsPublic }
	return slices.ContainsFunc(wanted, reaches) && !slices.ContainsFunc(wanted, refuses)
}

// unasked says whether GitHub is still to be asked about an address that may be that of a set, whose
// repository may be public since the last controller asked. After two passes each was asked, or its server
// gave no answer in both, and what the last controller knew holds.
func (k *Keeper) unasked(l Retirement, wanted []Wanted) bool {
	unasked := func(w Wanted) bool { return !w.known() && w.Unread.Code == "" }
	return k.looks < 2 && (slices.ContainsFunc(l.After, unasked) ||
		slices.ContainsFunc(wanted, func(w Wanted) bool { return w.at(l.Target) && unasked(w) }))
}

// reaches says whether what is wanted is of the target and of the runner group of a row: by their ids, or
// by their names while GitHub has not said the ids. A repository has one group.
func (w Wanted) reaches(r Row) bool {
	switch {
	case !w.at(r.Target):
		return false
	case w.RunnerGroup.GitHubID != 0:
		return w.RunnerGroup.GitHubID == r.RunnerGroup.GitHubID
	}
	return w.Target.Scope == address.Repository || labels.Fold(w.RunnerGroup.Name) == labels.Fold(r.RunnerGroup.Name)
}

// refused are the rows of the sets that get no jobs for that, also of those that go once others serve.
func (p Plan) refused() (all []Row) {
	for _, r := range p.Same {
		if r.Refused() {
			all = append(all, r)
		}
	}
	for _, l := range p.Retire {
		if l.Refused() {
			all = append(all, l.Row)
		}
	}
	return all
}

// sees writes down which sets of a target are in a runner group that lets in public repositories, by the
// groups that GitHub just gave, and changes the rows too. A later controller goes by that while GitHub does
// not answer. The group keeps the name by which its entry knows it. A set whose group is gone is judged by
// the default one, which has whatever is in no other.
func (k *Keeper) sees(ctx context.Context, p *pair, groups []RunnerGroup, rows []Row) error {
	var failed []error
	for i := range rows {
		r := &rows[i]
		at := func(w Wanted) bool { return w.Target.known() && w.at(r.Target) }
		of := slices.IndexFunc(groups, func(g RunnerGroup) bool { return g.GitHubID == r.RunnerGroup.GitHubID })
		if of < 0 {
			of = slices.IndexFunc(groups, func(g RunnerGroup) bool { return g.Default })
		}
		if of < 0 || r.State == Retiring || groups[of].Public == r.RunnerGroup.Public || !slices.ContainsFunc(p.wanted, at) {
			continue
		}
		r.RunnerGroup.Public = groups[of].Public
		_, err := k.writes(ctx, r.Wanted)
		failed = append(failed, err)
	}
	return errors.Join(failed...)
}

// refused gives for the log why sets that a pair wants get no jobs, once for each reason.
func (k *Keeper) refused(p *pair) error {
	wanted := k.wanted()
	var why []error
	for _, w := range p.wanted {
		first, _ := w.First(wanted)
		says := first.Refusal().Message
		if first.Refused() && !slices.ContainsFunc(why, func(other error) bool { return other.Error() == says }) {
			why = append(why, errors.New(says))
		}
	}
	return errors.Join(why...)
}
