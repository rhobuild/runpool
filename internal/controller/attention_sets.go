// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

const (
	// manyStarts is how many starts of runners of a scale set fail in a row before a person is told, and
	// not in one short trouble of the machine: several may begin at once.
	manyStarts = 3
	// tries is for how long the runners of a scale set take no job before a person is told. Two of them
	// are up to ten minutes apart, so the next one shows by then whether what stopped the last is over.
	tries = 10*time.Minute + shows
	// looksAgain is how long whoever keeps the scale sets may leave an address that gave no answer.
	looksAgain = 11 * time.Minute
)

// addresses tells what the state says is wrong with an address or with a scale set, each once for
// all whom it is about. A set that is retired is no more than the name of its runners.
func (j *judgement) addresses() {
	for _, one := range j.Host.UnservedTargets {
		if j.isWrong(one.ErrorInfo, one.URL) {
			j.tellFolded(Attention{one.Code, whom(one.Code, one.URL, one.RunnerGroup, ""), one.Message, one.Since})
		}
	}
	for _, one := range j.Sets {
		if one.State == state.ScaleSetRetired || !j.isWrong(one.ErrorInfo, one.Target.URL) {
			continue
		}
		group := one.RunnerGroup.Name
		if one.Target.Scope == address.Repository { // It has one, which no configuration names.
			group = ""
		}
		about := whom(one.Code, one.Target.URL, group, one.Name)
		if one.Code == configInvalid { // The reason is the same wherever the profile is served.
			about = one.Profile
		}
		j.tellFolded(Attention{one.Code, about, one.Message, one.Since}, part{"scale set", one.Name})
	}
}

// isWrong says whether a person is told of what is written of an address. That GitHub fails there is
// told after some time, and not once a session shows that it answers again: whoever wrote it looks only
// some minutes later. Any other code is told at once, also one that only a later version has.
func (j *judgement) isWrong(info state.ErrorInfo, url string) bool {
	if info.Code != scalesets.GitHubFailing {
		return info.Code != ""
	}
	return j.goesOn(info.Since, patience) && !j.unreached(info.Since, looksAgain) && !slices.ContainsFunc(j.Sets, func(one state.ScaleSet) bool {
		return one.State == state.ScaleSetServing && strings.EqualFold(one.Target.URL, url) &&
			one.SessionError == "" && one.SessionChangedAt.After(info.Since) && !j.goesOn(one.SessionChangedAt, looksAgain)
	})
}

// whom gives whom a code is about: a whole address, a runner group in it, or one scale set there.
func whom(code, url, group, set string) string {
	switch {
	case code == scalesets.CredentialRefused || code == scalesets.GitHubFailing:
		return url
	case code != scalesets.GroupMissing && code != scalesets.PublicRepository && set != "":
		return set + " at " + url
	case group == "":
		return url
	}
	return fmt.Sprintf("%s (runner group %s)", url, group)
}

// scaleSets tells what a scale set that serves shows with no code of its own. With one its reason is
// there. When nobody serves it any more, that is what is wrong.
func (j *judgement) scaleSets() {
	if !j.running {
		return
	}
	for _, one := range j.Sets {
		if one.State != state.ScaleSetServing || one.Code != "" && one.Code != scalesets.GitHubFailing {
			continue
		}
		j.session(one)
		if !j.isWrong(one.ErrorInfo, one.Target.URL) {
			j.runnersOf(one)
		}
	}
	j.oneOfAnAddress()
}

// session tells of a set whose session does not go well. While the loop of those who listen gives no
// sign, that is what is wrong. GitHub answers in a session each minute, also when there are no jobs, so
// it goes on since the last answer, or since each answer comes with something that fails, as a message
// that is not kept.
//
// One that hears nothing, and with which nothing failed, may only be beside others that are busy: each
// change of the room of the machine ends its question, and it asks again. So it is told of when its
// server answers in none of them.
func (j *judgement) session(one state.ScaleSet) {
	well := one.LastContactAt
	if one.SessionError != "" && one.SessionChangedAt.Before(well) {
		well = one.SessionChangedAt
	}
	since := later(later(well, one.StateChangedAt), j.Host.ControllerHeardSince)
	if j.isSilent(state.LoopSessions) || !j.goesOn(since, patience) || j.unreached(since, looksAgain) || one.SessionError == "" && j.answers(one.Target.Server) {
		return
	}
	j.tellFolded(Attention{sessionDown, one.Target.URL, "the session of a scale set at GitHub does not go as it should, so its jobs wait or come late: " +
		cmp.Or(one.SessionError, "no answer comes in it"), since}, part{"scale set", one.Name})
}

// answers says whether a server gave an answer to some session a short time ago.
func (j *judgement) answers(server string) bool {
	return slices.ContainsFunc(j.Sets, func(one state.ScaleSet) bool {
		return one.State == state.ScaleSetServing && one.Target.Server == server && !j.goesOn(one.LastContactAt, patience)
	})
}

// runnersOf tells of a set whose runners do not start, or start and take no job. One that waits for no
// job tries none, and has nothing to tell of the last one.
func (j *judgement) runnersOf(one state.ScaleSet) {
	about := one.Name + " at " + one.Target.URL
	// Starts that failed before the controller was heard again say nothing once their wait is over: it
	// tries again by itself.
	if one.ConsecutiveStartFailures >= manyStarts && !one.StartRetryAt.Before(j.Host.ControllerHeardSince) &&
		j.outlasts(one.StartFailingSince, state.Silence, append([]string{diskLow, diskUnmeasured, starting}, ofRunners...)...) {
		j.tell(Attention{runnerimage.StartFailing, about, fmt.Sprintf("the last %d runners of this scale set did not start, and the log says why; "+
			"the next one is not tried before %s", one.ConsecutiveStartFailures, one.StartRetryAt.UTC().Format(time.RFC3339)), one.StartFailingSince})
	}
	// Beside a session that fails it is the same trouble of GitHub, and just after it the next runner
	// has yet to show it over.
	if one.RunnerError != "" && one.SessionError == "" && j.asOf.Before(one.RunnerErrorUntil) && j.goesOn(later(one.RunnerErrorSince, one.SessionChangedAt), tries) {
		j.tell(Attention{runnerFailing, about, "the runners of this scale set start and take no job, so its jobs wait: " + one.RunnerError, one.RunnerErrorSince})
	}
}

// oneOfAnAddress leaves one thing of an address where GitHub gives no answer, neither to whoever keeps
// its scale sets nor in their sessions. That is the one that began first, which stays the same one for
// as long as both go on. A refused credential is why there is none.
func (j *judgement) oneOfAnAddress() {
	all := slices.Clone(j.all)
	j.all = slices.DeleteFunc(j.all, func(t thing) bool {
		return slices.ContainsFunc(all, func(other thing) bool {
			switch {
			case !strings.EqualFold(t.About, other.About):
				return false
			case t.Code == sessionDown:
				return other.Code == scalesets.CredentialRefused || other.Code == scalesets.GitHubFailing && !t.Since.Before(other.Since)
			}
			return t.Code == scalesets.GitHubFailing && other.Code == sessionDown && other.Since.Before(t.Since)
		})
	})
}
