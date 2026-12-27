// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

// line is a scale set of its own with its session open, and what GitHub has told
// it. Its one label is its name.
type line struct {
	at     place.Place
	client *scaleset.Client
	set    int
	label  string

	session *scaleset.MessageSessionClient
	last    int              // the message that was heard last
	waiting int              // the most jobs that a message said were waiting
	most    int              // the most that one said were assigned
	given   map[string]given // the jobs that were assigned here, each by its own number
}

// given is when a job was assigned here, and when GitHub says that it was queued.
type given struct{ at, queued time.Time }

const (
	// here is where the sets and the jobs of these questions are.
	here = place.RepositoryA
	// told is how long GitHub has to tell of a job that was queued.
	told = 2 * time.Minute
)

// listen makes a set and opens its session.
func listen(ctx context.Context, at place.Place) (*line, error) {
	l := &line{at: at, label: "runpool-" + strings.ToLower(rand.Text()), given: map[string]given{}}
	set, err := at.Set(ctx, here, place.Set{Name: l.label})
	if err != nil {
		return nil, err
	}
	l.set = set.ID
	if l.client, err = at.Client(here); err != nil {
		return nil, err
	}
	l.session, err = l.client.MessageSessionClient(ctx, l.set, l.label)
	return l, err
}

// end closes the session. When its context has ended, the set is removed with the
// session by whoever made the place.
func (l *line) end(ctx context.Context) error { return l.session.Close(ctx) }

// queue starts a run whose jobs ask for this set, and goes on announcing a number until
// GitHub has made them. A session that is silent for some 50 s may end, and the turns of
// the rounds that go at once may take longer.
func (l *line) queue(ctx context.Context, jobs, room int) (place.Batch, error) {
	var all []place.Job
	for number := range jobs {
		all = append(all, place.Job{Name: fmt.Sprintf("job %d", number+1), RunsOn: place.RunsOn{Labels: []string{l.label}}})
	}
	during, made := context.WithCancel(ctx)
	defer made()
	var lost error
	var polls sync.WaitGroup
	polls.Go(func() {
		for during.Err() == nil && lost == nil {
			lost = l.poll(during, ctx, room)
		}
	})
	batch, err := l.at.Queue(ctx, here, all...)
	made()
	polls.Wait()
	return batch, errors.Join(err, lost)
}

// announce polls with a number of runners until enough says that it has heard
// enough, or for a time. Which of the two came is for the caller to see.
func (l *line) announce(ctx context.Context, room int, lasts time.Duration, enough func() bool) error {
	during, done := context.WithTimeout(ctx, lasts)
	defer done()
	for !enough() {
		if during.Err() != nil {
			return ctx.Err() // none when only its time is over
		}
		if err := l.poll(during, ctx, room); err != nil {
			return err
		}
	}
	return nil
}

// never is for an announcement that lasts all its time.
func never() bool { return false }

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
		return nil // announce knows whose time was over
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
		l.given[job.JobID] = given{at, job.QueueTime}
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
