// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// ofRunners are the reasons for which the machine takes no jobs that show in its runners too: none is
// made, tried in an image or removed.
var ofRunners = []string{networksUnread, isolationUnchecked, isolationFailed}

// admission tells why the machine takes no jobs.
//
// That nobody could see yet whether it keeps a job in is told once it lasts, and its time goes on over the
// starts that follow one another, unlike that of anything else: a controller that ends in each start
// before it can take a job would else never be told.
func (j *judgement) admission() {
	a := j.Host.Admission
	switch code := j.closedFor(); code {
	case "", stopping, isolationFailed: // The last one is told by isolation.
	case starting:
		since, why := j.Host.StartingSince, a.Message
		switch {
		case since.IsZero():
			since = later(a.ChangedAt, j.Host.ControllerHeardSince)
		case since.Before(j.Host.ControllerHeardSince):
			why = "its controller ended before it could say whether one may, and began again. The log says why it ended"
		case a.Code != starting:
			why = "its controller has not said whether one may"
		}
		if j.age(since) >= patience && !j.waits() {
			j.tell(Attention{starting, "", "no job begins on this machine yet: " + why, since})
		}
	case isolationUnchecked:
		if j.age(later(a.ChangedAt, j.began())) >= patience {
			j.tell(Attention{code, "", "no job begins on this machine, since nobody could see whether it keeps one in: " + a.Message +
				". Once that is mended it is checked again within ten minutes", a.ChangedAt})
		}
	default:
		j.tell(Attention{code, "", a.Message, a.ChangedAt})
	}
	j.isolation()
}

// isolation tells that the machine did not keep a job in when it was last checked. It is told beside any
// other cause, since admission says the first one alone: whoever mends that one would only then hear of
// this. What a controller before found has its time again, until this one has checked the machine itself.
func (j *judgement) isolation() {
	h := j.Host
	found, since := strings.Join(h.IsolationFailures, ", "), h.IsolationFailingSince
	if h.Admission.Code == isolationFailed { // It has what was seen too.
		found = h.Admission.Message
	}
	if found == "" || h.IsolationCheckedAt.Before(h.ControllerHeardSince) && j.age(j.began()) < patience {
		return
	}
	if since.IsZero() {
		since = h.Admission.ChangedAt
	}
	j.tell(Attention{isolationFailed, "", "no job begins on this machine, since it does not keep one in: " + found +
		". What has to be mended is its container engine, its kernel or its firewall. It is checked again within ten minutes", since})
}

// closedFor gives the code for which the machine takes no jobs, or nothing when it does. While nobody has
// judged it since the start, that it takes jobs, that it stops, or why it took none is of the controller
// before. What came of the last check stays, and has its time again. And while no image serves nobody can
// check it, so that is of before too.
func (j *judgement) closedFor() string {
	a := j.Host.Admission
	checked := a.Code == isolationUnchecked || a.Code == isolationFailed
	former := !j.Host.StartingSince.IsZero() && !checked
	if a.State == state.AdmissionUnknown || former || checked && j.imageless() {
		return starting
	}
	return a.Code
}

// began is the first of the starts that follow one another when none of them judged the machine, and else
// since when the controller is heard.
func (j *judgement) began() time.Time {
	if first := j.Host.StartingSince; !first.IsZero() {
		return first
	}
	return j.Host.ControllerHeardSince
}

// imageless says whether no image serves, so the check of the machine waits for one, as each job does. What
// is wrong with the images is told, or that none comes.
func (j *judgement) imageless() bool {
	return j.settled() && !slices.ContainsFunc(j.Images, func(one state.Image) bool {
		return (one.State == state.ImageCurrent || one.State == state.ImagePrevious) && (one.Code == "" || one.Code == runnerimage.RegistryFailing)
	})
}

// waits says whether the first check of the machine waits for what ends by itself or has a name of its
// own: an image, or the room that is taken, by jobs or by what cannot be removed. A check that goes on ends
// within its time, and a loop that keeps it back is told too. But in a controller that has just begun
// either may be what ended the ones before it.
func (j *judgement) waits() bool {
	here, tried := false, false
	for _, one := range j.Runners {
		here = here || one.State != state.RunnerRemoved
		tried = tried || one.ScaleSetID == 0 && (one.State == state.RunnerCreating || one.State == state.RunnerProvisioned)
	}
	if j.imageless() || j.settled() && here && !tried {
		return true
	}
	kept := tried || len(j.silent) > 0 || slices.ContainsFunc(j.Loops, func(l state.Loop) bool { return l.Error != "" })
	return kept && j.age(j.Host.ControllerHeardSince) >= patience
}

// comesOf says whether the machine takes no jobs for one of these reasons, or did not until some minutes
// ago. Those who look at what it keeps from its work do so one after the other, so once that is over
// each has some time to find it so.
func (j *judgement) comesOf(reasons ...string) bool {
	code := j.closedFor()
	switch {
	case len(reasons) == 0:
		return false
	case slices.Contains(reasons, code), (code == "" || code == starting) && !j.goesOn(j.Host.Admission.ChangedAt, state.Silence):
		return true
	}
	// Another cause may be shown before this one.
	return slices.Contains(reasons, isolationFailed) && len(j.Host.IsolationFailures) > 0 && !j.imageless()
}

// unreached says whether something outside that gives no answer since some moment is told by the machine,
// whose check has to reach what a job does: it cannot be made, or could not until it passed. Whoever was
// not answered looks again only some time later.
func (j *judgement) unreached(since time.Time, looks time.Duration) bool {
	h := j.Host
	return j.closedFor() == isolationUnchecked ||
		h.Admission.State == state.AdmissionOpen && since.Before(h.IsolationCheckedAt) && j.age(h.IsolationCheckedAt) < looks
}
