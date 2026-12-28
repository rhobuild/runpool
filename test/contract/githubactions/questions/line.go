// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/actions/scaleset"
)

// line is a scale set with its session open.
type line struct {
	client  *scaleset.Client
	set     int
	session *scaleset.MessageSessionClient
	closed  bool
	last    int // the message that was heard last
	heard
}

// heard is what the messages of a set have told.
type heard struct {
	waiting int              // the most jobs that one said were waiting
	most    int              // the most that one said were assigned
	given   map[string]given // the jobs that were assigned to the set, each by its own number
}

// given is a job that was assigned to a set: its name in its run, when the set heard of it,
// and when GitHub says that it was queued and that it was assigned.
type given struct {
	run                  int64
	name                 string
	at, queued, assigned time.Time
}

func (h heard) clone() heard {
	h.given = maps.Clone(h.given)
	return h
}

// owner is whose each session is. The name of a set would serve, and a question writes the
// longest one, which may be too long for it.
const owner = "runpool"

// open opens the session of a set.
func open(ctx context.Context, client *scaleset.Client, set int) (*line, error) {
	session, err := client.MessageSessionClient(ctx, set, owner)
	if err != nil {
		return nil, err
	}
	return &line{client: client, set: set, session: session, heard: heard{given: map[string]given{}}}, nil
}

// end closes the session, once. When its context has ended, the set is removed with the
// session by whoever made the place.
func (l *line) end(ctx context.Context) error {
	if l.closed {
		return nil
	}
	err := l.session.Close(ctx)
	l.closed = err == nil
	return err
}

// poll asks for one message during a time, and writes down what it tells. The
// client repeats by itself a call that failed, and what a hidden try took would be
// read as a delay of GitHub's, so here it repeats none.
func (l *line) poll(during, ctx context.Context, room int) error {
	once := func(c *scaleset.RetryConfig) { c.Max = 0 }
	during, ctx = scaleset.WithRequestRetry(during, once), scaleset.WithRequestRetry(ctx, once)
	token := l.session.Session().MessageQueueAccessToken
	message, err := l.session.GetMessage(during, l.last, room)
	switch {
	case err != nil && during.Err() != nil:
		return nil // whoever gave the time knows that it is over
	case err != nil:
		return err
	case message != nil:
		if err := l.hear(ctx, message, time.Now()); err != nil {
			return err
		}
	}
	if l.session.Session().MessageQueueAccessToken != token {
		return errors.New("the token of the queue ended, and its renewal took a part of the time")
	}
	return nil
}

// hear writes down what a message tells, takes what it offers and acknowledges it.
func (l *line) hear(ctx context.Context, message *scaleset.RunnerScaleSetMessage, at time.Time) error {
	l.last = message.MessageID
	if said := message.Statistics; said != nil {
		l.most = max(l.most, said.TotalAssignedJobs)
		l.waiting = max(l.waiting, said.TotalAvailableJobs)
	}
	for _, job := range message.JobAssignedMessages {
		l.given[job.JobID] = given{job.WorkflowRunID, job.JobDisplayName, at, job.QueueTime, job.ScaleSetAssignTime}
	}
	var offered []int64
	for _, job := range message.JobAvailableMessages {
		offered = append(offered, job.RunnerRequestID)
	}
	if len(offered) > 0 {
		if _, err := l.session.AcquireJobs(ctx, offered); err != nil {
			return err
		}
	}
	return l.session.DeleteMessage(ctx, message.MessageID)
}
