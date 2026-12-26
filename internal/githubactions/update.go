// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"
	"time"

	"github.com/actions/scaleset"
)

// Update is what one poll brought. With no ID it brought nothing.
type Update struct {
	ID int64
	// Assigned is how many jobs the scale set has, when it is Counted. It is the one
	// number that says how many runners are needed: a message may come twice, late or
	// with no word of a job, and the next number is right again.
	Assigned int
	Counted  bool
	// Started and Completed name the jobs that began and ended. No runner is started
	// for one of them.
	Started, Completed []Job
	// AcquireError is what refused the offers of the message. No offer of GitHub has been
	// seen, so nobody knows whether one that it granted all the same is in its next
	// number, or whether one that was left comes again.
	AcquireError error
	// Unread is why the content could not be read. The message is handled like any
	// other, with its number when it is Counted, and none of its offers is taken.
	Unread error
}

// Job is what GitHub says of one job.
type Job struct {
	ID, Owner, Repository, Workflow, Name, Event string
	Run                                          int64
	Labels                                       []string
	Runner, Result                               string
	Queued, Assigned, Taken, Finished            time.Time
}

// Poll announces how many jobs there is room for, waits for a message, and takes the
// jobs that it offers, up to that number. Handled has to follow each message. A message
// that was read is given even when ctx ended meanwhile, and AcquireError says so.
func (s *Session) Poll(ctx context.Context, room int) (Update, error) {
	room = max(room, 0)
	msg, seen, err := s.next(ctx, polling, room)
	if e, ours := errors.AsType[*Error](err); ours && e.message.ID != 0 {
		u := e.message
		u.Unread = e
		return u, nil
	}
	if err != nil || msg == nil {
		return Update{}, err
	}
	u := Update{ID: int64(msg.MessageID), Assigned: seen.Assigned, Counted: seen.Counted}
	for _, j := range msg.JobStartedMessages {
		u.Started = append(u.Started, jobOf(j.JobMessageBase, j.RunnerName, ""))
	}
	for _, j := range msg.JobCompletedMessages {
		u.Completed = append(u.Completed, jobOf(j.JobMessageBase, j.RunnerName, j.Result))
	}
	var offers []int64
	for _, j := range msg.JobAvailableMessages {
		offers = append(offers, j.RunnerRequestID)
	}
	if offers = offers[:min(len(offers), room)]; len(offers) > 0 {
		_, u.AcquireError = s.acquire(ctx, creating, offers)
	}
	return u, nil
}

func jobOf(b scaleset.JobMessageBase, runner, result string) Job {
	return Job{
		ID: b.JobID, Owner: b.OwnerName, Repository: b.RepositoryName, Workflow: b.JobWorkflowRef, Name: b.JobDisplayName,
		Event: b.EventName, Run: b.WorkflowRunID, Labels: b.RequestLabels, Runner: runner, Result: result,
		Queued: b.QueueTime, Assigned: b.ScaleSetAssignTime, Taken: b.RunnerAssignTime, Finished: b.FinishTime,
	}
}

// message gives what serves of a message whether the client could read it or not: its
// id, how many jobs the scale set has, and its type. It takes each field alone, so one
// that is bad costs no other, and what is too long has all that came before it was cut.
// The client gives zero for a number that is not there, and here it is not Counted.
func (a *answer) message() (m Update, kind string) {
	if a.place != queue || !a.good() || !a.came() {
		return Update{}, ""
	}
	// Names are read in any case, as the client does it, and the last of two counts.
	as := json.JoinOptions(jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true), json.MatchCaseInsensitiveNames(true))
	text := a.text()
	end := int64(text.Len())
	in := jsontext.NewDecoder(text, as)
	if begin, err := in.ReadToken(); err != nil || begin.Kind() != '{' {
		return Update{}, ""
	}
	for in.PeekKind() == '"' {
		token, err := in.ReadToken()
		if err != nil {
			break
		}
		name := strings.ToLower(token.String())
		value, err := in.ReadValue()
		if err != nil || value.Kind() == '0' && in.InputOffset() == end {
			break // the text was cut, and a number at its end may be a part of one
		}
		into := func(v any) bool {
			return json.Unmarshal(value, v, as) == nil //nolint:forbidigo // GitHub says more than what serves here
		}
		var numbers struct {
			Assigned *int `json:"totalAssignedJobs"`
		}
		switch name {
		case "messageid":
			if !into(&m.ID) {
				m.ID = 0
			}
		case "messagetype":
			if !into(&kind) {
				kind = ""
			}
		case "statistics":
			m.Assigned, m.Counted = 0, false
			if into(&numbers) && numbers.Assigned != nil && *numbers.Assigned >= 0 {
				m.Assigned, m.Counted = *numbers.Assigned, true
			}
		}
	}
	if m.ID < 1 {
		return Update{}, ""
	}
	return m, kind
}
