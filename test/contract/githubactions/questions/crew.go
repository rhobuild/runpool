// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

const (
	// here is where the jobs of these questions are, and the sets that need no other
	// address.
	here = place.RepositoryA
	// told is how long GitHub has to tell of a job that was queued.
	told = 2 * time.Minute
	// settles is how long nothing more has to come.
	settles = 30 * time.Second
	// noted is how long a set announces a number until GitHub goes by it.
	noted = 5 * time.Second
	// lapses is how long GitHub leaves a job to a set when no runner takes it. Then it
	// takes the job back by itself, and gives it again under another number.
	lapses = 5 * time.Minute
)

// word is a name or a label that nothing else at GitHub has.
func word() string { return "runpool-" + strings.ToLower(rand.Text()) }

// offer is a scale set to make, and how an answer tells of it. Its group is the default one
// when it names none.
type offer struct {
	told   string
	at     place.Address
	name   string
	labels []string
	group  place.Group
}

// errand is a job, how an answer tells of it, and the sets that may be given it, by their
// place: one alone, any of several, or none when nobody may.
type errand struct {
	told string
	asks place.RunsOn
	to   []int
	// proves is of a job that shows that jobs reach its set at all. When it reaches
	// nobody, who got the others says nothing.
	proves bool
}

// wrong says that a job went where it may not, or twice. Nothing that comes later makes
// that right.
func (e errand) wrong(sets []int) bool {
	return len(sets) > 1 || len(sets) == 1 && !slices.Contains(e.to, sets[0])
}

// crew is the scale sets of a round, which poll at once, and the jobs that it queued. Each
// is known by its place.
type crew struct {
	at      *round
	clients map[place.Address]*scaleset.Client
	lines   []*line
	heard   []heard // what each set has heard, as its last poll left it
	jobs    []errand
	runs    []int64 // the run of each job, or 0 until GitHub has said its number
}

func newCrew(r *round) *crew { return &crew{at: r, clients: map[place.Address]*scaleset.Client{}} }

// add makes a set and opens its session, which the end of the round closes. The set is
// removed by whoever made the place. The sets of one address share a client, since each new
// one begins with requests that count for the App.
func (c *crew) add(ctx context.Context, one offer) (*line, error) {
	if c.clients[one.at] == nil {
		client, err := c.at.Client(one.at)
		if err != nil {
			return nil, err
		}
		c.clients[one.at] = client
	}
	set, err := c.at.Set(ctx, one.at, place.Set{Name: one.name, Labels: one.labels, Group: one.group.Number})
	if err != nil {
		return nil, err
	}
	if one.group.Name != "" && set.RunnerGroupName != one.group.Name {
		return nil, errors.New("GitHub made a set in another group than the one that it was asked for")
	}
	l, err := open(ctx, c.clients[one.at], set.ID)
	if err != nil {
		return nil, err
	}
	c.at.later(l.end)
	c.lines, c.heard = append(c.lines, l), append(c.heard, heard{})
	return l, nil
}

// queue starts a run with these jobs, which the end of the round cancels. Every set goes on
// announcing a number until GitHub has made them: a session that is silent for some 50 s may
// end, and the turns of the rounds that go at once may take longer.
func (c *crew) queue(ctx context.Context, jobs []errand, lasts time.Duration, room int) (place.Batch, error) {
	first := len(c.jobs)
	c.jobs, c.runs = append(c.jobs, jobs...), append(c.runs, make([]int64, len(jobs))...)
	var asked []place.Job
	for i, one := range jobs {
		asked = append(asked, place.Job{Name: jobName(first + i), RunsOn: one.asks, Lasts: lasts})
	}
	during, made := context.WithCancel(ctx)
	defer made()
	var refused error
	var polling sync.WaitGroup
	polling.Go(func() { refused = c.poll(during, ctx, room, never) })
	batch, err := c.at.Queue(ctx, here, asked...)
	made()
	polling.Wait()
	if batch.Run != 0 { // it may be there though its jobs are not
		c.at.later(func(ctx context.Context) error { return c.at.Cancel(ctx, batch) })
		for i := first; i < len(c.runs); i++ {
			c.runs[i] = batch.Run
		}
	}
	return batch, errors.Join(err, refused, c.strange())
}

// jobName is the name of a job by its place in its round.
func jobName(job int) string { return fmt.Sprintf("job %d", job+1) }

// placeOf is the place of a job that a set was given, or -1 when it is none of the round:
// another run may have jobs of the same names.
func (c *crew) placeOf(one given) int {
	for job, run := range c.runs {
		if run == one.run && jobName(job) == one.name {
			return job
		}
	}
	return -1
}

// strange refuses a job that the round did not queue. Nobody can tell one while GitHub has
// not said the number of a run.
func (c *crew) strange() error {
	if slices.Contains(c.runs, 0) {
		return nil
	}
	for _, set := range c.heard {
		for _, one := range set.given {
			if c.placeOf(one) < 0 {
				return errors.New("a set was given a job that its round did not queue")
			}
		}
	}
	return nil
}

// never is for an announcement that lasts all its time.
func never() bool { return false }

// announce has every set announce a number until enough says that they have heard enough,
// or for a time. Which of the two came is for the caller to see.
func (c *crew) announce(ctx context.Context, room int, lasts time.Duration, enough func() bool) error {
	during, done := context.WithTimeout(ctx, lasts)
	defer done()
	if err := c.poll(during, ctx, room, enough); err != nil {
		return err
	}
	return ctx.Err() // none when only its time is over
}

// poll has every set poll with a number until a time is over, enough says that they have
// heard enough, or a poll is refused.
func (c *crew) poll(during, ctx context.Context, room int, enough func() bool) error {
	if enough() {
		return nil
	}
	during, done := context.WithCancel(during)
	defer done()
	type report struct {
		set int
		heard
		err error
	}
	reports := make(chan report)
	var polls sync.WaitGroup
	for i, l := range c.lines {
		polls.Go(func() {
			for refused := false; !refused && during.Err() == nil; {
				err := l.poll(during, ctx, room)
				reports <- report{i, l.clone(), err}
				refused = err != nil
			}
		})
	}
	go func() {
		polls.Wait()
		close(reports)
	}()
	var refused []error
	for r := range reports {
		c.heard[r.set] = r.heard
		if err := errors.Join(r.err, c.strange()); err != nil {
			refused = append(refused, err)
		}
		if len(refused) > 0 || enough() {
			done()
		}
	}
	return errors.Join(refused...)
}

// arrival is a job that a set was given, each by its place.
type arrival struct {
	given
	job, set int
}

// arrivals are the jobs of the round that its sets were given, in the order in which GitHub
// assigned them.
func (c *crew) arrivals() []arrival {
	var all []arrival
	for set, heard := range c.heard {
		for _, one := range heard.given {
			if job := c.placeOf(one); job >= 0 {
				all = append(all, arrival{one, job, set})
			}
		}
	}
	slices.SortFunc(all, func(a, b arrival) int { return a.assigned.Compare(b.assigned) })
	return all
}

// first is when a set first heard of each job that one was given. A job may lapse, and come
// again.
func (c *crew) first() map[int]time.Time {
	first := map[int]time.Time{}
	for _, one := range slices.Backward(c.arrivals()) {
		first[one.job] = one.at
	}
	return first
}

// errEnded is of a job that GitHub or a person ended before a machine had it. Nobody knows
// where it would have gone.
var errEnded = errors.New("ended, and no machine had had it")

// ran reads a run and tells which of its jobs something ran that is none of the sets, since
// these have no runner.
func (c *crew) ran(ctx context.Context, batch place.Batch) (map[int]bool, error) {
	records, err := c.at.Jobs(ctx, batch)
	if err != nil {
		return nil, err
	}
	stand := map[string]place.Record{}
	for _, one := range records {
		stand[one.Name] = one
	}
	ran := map[int]bool{}
	for job, run := range c.runs {
		if run != batch.Run {
			continue
		}
		one, ok := stand[jobName(job)]
		switch {
		case !ok:
			return nil, fmt.Errorf("the run does not tell of its %s", jobName(job))
		case one.Runner != "":
			ran[job] = true
		case one.State == "completed":
			return nil, fmt.Errorf("the %s %w", jobName(job), errEnded)
		}
	}
	return ran, nil
}

// idle refuses a run of which something else than the sets ran a job.
func (c *crew) idle(ctx context.Context, batch place.Batch) error {
	ran, err := c.ran(ctx, batch)
	if err == nil && len(ran) > 0 {
		err = fmt.Errorf("a machine that is of no set ran %d jobs of a round", len(ran))
	}
	return err
}
