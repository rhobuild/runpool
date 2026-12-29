// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package doctor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
)

// inAll is how long GitHub has for all that it is asked. Each call has a limit of its own.
const inAll = 2 * time.Minute

// github judges what GitHub answers at each address of the configuration, and tells what the next controller
// would do with the scale sets there. What is refused at one address hides nothing of the others.
func (l *look) github(ctx context.Context) {
	if l.File == nil {
		l.says(NotLookedAt, "GitHub", "its addresses and the credentials for them are in the configuration, which was not taken")
		return
	}
	a := asked{look: l, there: l.Addresses(), failing: map[string]error{}, unusable: map[string]error{}, architecture: labels.Architecture(cmp.Or(l.facts.Architecture, runtime.GOARCH))}
	defer a.there.Leave()
	ctx, enough := context.WithTimeoutCause(ctx, inAll, fmt.Errorf("the %s that GitHub has for all that it is asked were over", inAll))
	defer enough()
	at := make([][]scalesets.Wanted, len(a.there.Entries)) // what each of them wants
	for i, e := range a.there.Entries {
		at[i] = a.opens(ctx, e)
	}
	wanted := slices.Concat(at...)
	if l.untold != nil {
		l.says(NotLookedAt, "the scale sets", "which of them a controller would make, keep or take away depends on those that the state has, and it did not say them: %v", l.untold)
		return
	}
	plan := scalesets.Compare(wanted, l.sets)
	for i, e := range a.there.Entries {
		refused := false
		for _, w := range at[i] {
			switch first, otherwise := w.First(wanted); {
			case w.Unread.Code != "":
			case otherwise || !first.Refused():
				a.serves(ctx, e, w, wanted, plan)
			case !refused: // It is of the address, whatever the profile.
				refused = true
				a.refuses(first, where(w))
			}
		}
	}
	for _, r := range plan.Retire {
		a.goes(ctx, r, wanted)
	}
}

// asked is one look at GitHub, which can change nothing there.
type asked struct {
	*look
	there        controller.Addresses
	failing      map[string]error // the servers that failed or gave no answer: each further question would take as long
	unusable     map[string]error // those at which nobody could ask by one of the credentials, for its file
	architecture string
}

// by gives who reads at an address, unless its server is failing.
func (a asked) by(ctx context.Context, e scalesets.Entry) (scalesets.Reader, error) {
	if err := a.failing[e.Address.Host]; err != nil {
		return nil, err
	}
	return a.there.Read(ctx, e)
}

// opens says whether GitHub lets a controller serve an address, and gives what is wanted there. Whoever may
// read an organization may have no right to its scale sets, so GitHub is asked for one too, by any name.
func (a asked) opens(ctx context.Context, e scalesets.Entry) []scalesets.Wanted {
	resolve := func(by scalesets.Reader, err error) ([]scalesets.Wanted, error) {
		all, _, err := scalesets.Resolve(ctx, by, err, e.Address, []scalesets.Entry{e}, a.architecture)
		return all, err
	}
	by, err := a.by(ctx, e)
	wants, err := resolve(by, err)
	if err == nil {
		if _, _, err = by.SetNamed(ctx, wants[0].RunnerGroup.GitHubID, wants[0].Profile); err != nil {
			wants, err = resolve(nil, err)
		}
	}
	about := "the address " + where(wants[0])
	if err == nil {
		a.says(Good, about, "the credential %s opens it", e.Credential)
		return wants
	}
	why := a.heard(ctx, e.Address.Host, err)
	_, answered := errors.AsType[*scalesets.Failure](err)
	switch code := wants[0].Unread.Code; {
	case ctx.Err() != nil, code == scalesets.GitHubFailing:
		a.says(NotLookedAt, about, "%s", why)
	case code == scalesets.GroupMissing:
		a.says(Bad, about, "%s. Make it at GitHub, or give runnerGroup the name of one that is there", why)
	case !answered: // What is wrong with the file of a credential is told of that one.
		a.unusable[e.Address.Host] = errors.New(why)
		a.says(NotLookedAt, about, "GitHub was not asked: %s", why)
	default:
		a.says(Bad, about, "the credential %s does not open it: %s\nThe address has to be there, and the credential needs write permission for %s", e.Credential, why, right(e.Address.Scope))
	}
	return wants
}

// refuses tells of an address where a controller takes no jobs, since anybody could send them.
func (a asked) refuses(w scalesets.Wanted, at string) {
	instead := "Make the repository private at GitHub"
	if w.Target.Scope != address.Repository {
		instead = "Close that runner group to public repositories at GitHub"
	}
	a.says(Bad, "the address "+at, "%s\nA controller takes no jobs there. %s, or accept that with unsafePublicRepositories: true in the entry of that address",
		w.Refusal().Message, instead)
}

// serves says by which word a workflow gets a profile at an address, and what a controller does for it.
func (a asked) serves(ctx context.Context, e scalesets.Entry, w scalesets.Wanted, wanted []scalesets.Wanted, plan scalesets.Plan) {
	about := "runs-on: " + w.Profile + " at " + where(w)
	if first, otherwise := w.First(wanted); otherwise {
		a.says(Warning, about, "that address is of the same %s as %s, which comes before it in the configuration. One scale set serves both as that one asks, "+
			"and the credential, the cacheVolume and the unsafePublicRepositories of this one change nothing: take one of the two out", w.Target.Scope, first.Target.URL)
		return
	} else if first.Target.URL != w.Target.URL {
		a.says(Good, about, "one scale set serves it and %s, since both are of one %s", first.Target.URL, w.Target.Scope)
		return
	}
	r, is := plan.Row(w)
	has := false
	if is {
		by, err := a.by(ctx, e)
		if err == nil {
			has, err = scalesets.Has(ctx, by, r)
		}
		if err != nil {
			a.says(NotLookedAt, about, "whether GitHub still has its scale set %s is not known: %s", r.Name, a.heard(ctx, e.Address.Host, err))
			return
		}
	}
	switch {
	case has:
		a.says(Good, about, "GitHub has its scale set %s, and a controller goes on with it", r.Name)
	case r.State == scalesets.Serving:
		a.says(Warning, about, "GitHub does not have its scale set %s any more as it was made. A controller makes another one", r.Name)
	case r.State == scalesets.Failed:
		a.says(Bad, about, "GitHub did not make its scale set as a controller last asked: %s\nNo job gets this profile here until it does. A controller asks again by itself", r.ErrorInfo.Message)
	default:
		a.says(Good, about, "a controller makes its scale set")
	}
}

// goes tells what becomes of a scale set that the configuration does not ask for as it is, and who gets its jobs.
func (a asked) goes(ctx context.Context, r scalesets.Retirement, wanted []scalesets.Wanted) {
	about := "the scale set " + r.Name + " at " + r.Target.URL
	if i := slices.IndexFunc(r.After, func(w scalesets.Wanted) bool { return w.Unread.Code != "" }); i >= 0 {
		a.says(NotLookedAt, about, "a controller leaves it as it is until what is told of the address %s is over, and only then knows whether it is still the right one", where(r.After[i]))
		return
	}
	if slices.ContainsFunc(wanted, func(w scalesets.Wanted) bool {
		return strings.EqualFold(w.Target.URL, r.Target.URL) && w.Target.GitHubID != 0 && w.Target.GitHubID != r.Target.GitHubID
	}) {
		a.says(Warning, about, "that address is of another %s now. No controller can take this one away, and it stays for as long as the one that it was made for. "+
			"When that one only has another name now, delete the scale set there yourself", r.Target.Scope)
		return
	}
	verdict, why, then := Warning, "the configuration does not ask for it any more", "A controller takes it away"
	if len(r.After) > 0 {
		why, then = "the configuration asks for another one in its place", "A controller makes that one, and takes this one away once it serves"
		if first, _ := r.After[0].First(wanted); first.Refused() {
			then = "A controller makes that one once jobs are taken at the address " + where(first) + ", and takes this one away then"
		}
	}
	err := a.failing[r.Target.Server]
	var found scalesets.Found
	if err == nil {
		found, err = a.there.Find(ctx, r.Row)
	}
	if by := a.unusable[r.Target.Server]; by != nil && scalesets.Unreachable(err) { // That one may open it.
		err = by
	}
	switch {
	case ctx.Err() == nil && scalesets.Unreachable(err):
		then = "No controller can take this one away, so it stays for as long as that address does: " + a.heard(ctx, r.Target.Server, err) +
			"\nA controller asks by each credential that the configuration uses at that server: have one there that opens this address, or delete the scale set yourself"
	case err != nil:
		verdict, then = NotLookedAt, "Whether a controller can take this one away is not known: "+a.heard(ctx, r.Target.Server, err)
	case !found.There:
		then = "GitHub does not have this one, so there is nothing to take away"
	}
	a.says(verdict, about, "%s. %s%s", why, then, jobs(r, wanted))
}

// jobs says who gets the jobs that a scale set got, on lines of their own.
func jobs(r scalesets.Retirement, wanted []scalesets.Wanted) (says string) {
	var to, lost []string
	for _, w := range wanted {
		one := "the profile " + w.Profile
		if w.Target.Scope != address.Repository {
			one += " at " + where(w) + ", when that group lets it in"
		}
		if w.MayGet(r.Profile, r.Target) && !slices.Contains(to, one) {
			to = append(to, one)
		}
	}
	for _, label := range r.Labels {
		if slices.ContainsFunc(wanted, func(w scalesets.Wanted) bool { return w.MayGet(label, r.Target) }) {
			continue
		}
		var own []string // the addresses within that one which have a set for the label
		for _, w := range wanted {
			if r.MayGet(label, w.Target) && w.MayGet(label, w.Target) && !slices.Contains(own, w.Target.URL) {
				own = append(own, w.Target.URL)
			}
		}
		if len(own) > 0 {
			label += " (unless it is of " + strings.Join(own, " or ") + ")"
		}
		lost = append(lost, label)
	}
	if len(r.After) == 0 && len(to) > 0 {
		says += "\nA job there with runs-on: " + r.Profile + " goes to " + strings.Join(to, ", or to ")
	}
	if len(lost) > 0 {
		says += "\nNo scale set of this configuration gets a job there with runs-on: " + strings.Join(lost, " or ")
	}
	return says
}

// heard gives for a person what became of a question, with GitHub's ids of the calls, and keeps whether its
// server failed or was silent.
func (a asked) heard(ctx context.Context, server string, err error) string {
	if ctx.Err() != nil {
		return context.Cause(ctx).Error()
	}
	says := err.Error()
	if ids := scalesets.Requests(err); len(ids) > 0 {
		says += " (request " + strings.Join(ids, ", ") + ")"
	}
	if limited, waits := errors.AsType[*runners.Limited](err); waits && limited.For > 0 {
		says += ", ask again in " + limited.For.Round(time.Second).String()
	}
	switch failure, failed := errors.AsType[*scalesets.Failure](err); {
	case !failed:
	case failure.Status == 0:
		a.failing[server] = errors.New("its server gave no answer to a question before this one")
	case failure.Status >= 500:
		a.failing[server] = errors.New("its server failed at a question before this one")
	}
	return says
}

func where(w scalesets.Wanted) string {
	if w.Target.Scope == address.Repository {
		return w.Target.URL
	}
	return w.Target.URL + " in the runner group " + w.RunnerGroup.Name
}

// right is what a credential needs the permission to write to serve an address, by GitHub's name for it.
func right(of address.Scope) string {
	switch of {
	case address.Repository:
		return "Administration of that repository"
	case address.Organization:
		return "Self-hosted runners of that organization"
	case address.Enterprise:
	}
	return "the self-hosted runners of that enterprise"
}
