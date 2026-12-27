// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package listen

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

const (
	repository = "acme/app"
	label      = "linux"
)

// world is a Loop that listens to a set of the simulated GitHub by the client of the
// product, and what it told.
type world struct {
	*testing.T
	github *simulator.GitHub
	loop   Loop
	began  time.Time
	stop   chan struct{}
	over   chan error

	mu      sync.Mutex
	room    int
	changed chan struct{}
	said    said
}

// said is all that the loop told, in its order.
type said struct {
	taken []number
	kept  []githubactions.Update
	beats []beat
	why   []error // what each opening was told
	log   string
}

// number is how many jobs the set has, as a message says or an opening.
type number struct {
	jobs    int
	opening bool
}

// beat is a sign of life, and when it came.
type beat struct {
	at time.Duration
	Pass
}

// play has a set with room for one job. The body changes the loop, and starts it.
func play(t *testing.T, change func(*simulator.Behavior), body func(w *world)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		behavior := simulator.Measured()
		if change != nil {
			change(&behavior)
		}
		w := &world{T: t, github: simulator.New(behavior), room: 1, changed: make(chan struct{}), stop: make(chan struct{}), over: make(chan error, 1)}
		client, err := githubactions.NewClient(githubactions.ClientConfig{ConfigURL: "https://github.com/" + repository,
			Credential: credential.Secret{Token: secret.Hide(simulator.Token)}, Transport: w.github.Transport(t)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(client.Close)
		set, err := client.EnsureScaleSet(t.Context(), "", label, 0, false, func() error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		w.loop = Loop{
			Open: func(ctx context.Context, last error) (Session, error) {
				w.is(func() { w.said.why = append(w.said.why, last) })
				return client.OpenSession(ctx, set.ID, "test")
			},
			Room: func() (int, <-chan struct{}) {
				w.mu.Lock()
				defer w.mu.Unlock()
				return w.room, w.changed
			},
			Taken: func(jobs int, opening bool) {
				w.is(func() { w.said.taken = append(w.said.taken, number{jobs, opening}) })
			},
			Keep: func(_ context.Context, u githubactions.Update) error {
				w.is(func() { w.said.kept = append(w.said.kept, u) })
				return nil
			},
			Beat: func(ctx context.Context, p Pass) {
				if ctx.Err() == nil { // as a store that writes it down
					w.is(func() { w.said.beats = append(w.said.beats, beat{time.Since(w.began), p}) })
				}
			},
			Log: slog.New(slog.NewTextHandler(w, nil)),
		}
		body(w)
	})
}

func (w *world) is(do func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	do()
}

// Write takes the log.
func (w *world) Write(p []byte) (int, error) {
	w.is(func() { w.said.log += string(p) })
	return len(p), nil
}

// told gives what the loop told until now.
func (w *world) told() said {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.said
}

// run starts the loop, which ends with the test if it does not before.
func (w *world) run() {
	w.began = time.Now()
	go func() { w.over <- w.loop.Run(w.Context(), w.stop) }()
	w.pass(0)
}

// pass lets the clock of the bubble go on, with all that is to happen meanwhile.
func (w *world) pass(d time.Duration) {
	time.Sleep(d) //nolint:forbidigo // in a bubble it moves the simulated clock, and waits for no machine
	synctest.Wait()
}

// changes gives the set another room.
func (w *world) changes(room int) {
	w.is(func() {
		w.room = room
		close(w.changed)
		w.changed = make(chan struct{})
	})
	w.pass(0)
}

// ends has the loop leave, and gives how long that took and its error.
func (w *world) ends() (took time.Duration, err error) {
	began := time.Now()
	close(w.stop)
	err = <-w.over
	return time.Since(began), err
}

// queue starts a job that no runner takes.
func (w *world) queue() simulator.Run {
	run := w.github.Queue(simulator.Job{Repository: repository, Labels: []string{label}})
	w.pass(0)
	return run
}

// has says whether the set was given a job.
func (w *world) has(run simulator.Run) bool { return w.github.Job(run).Set == label }

// asked gives when GitHub was asked for something since the loop began.
func (w *world) asked(route simulator.Route) (at []time.Duration) {
	for _, c := range w.github.Calls() {
		if c.Route == route && !c.At.Before(w.began) {
			at = append(at, c.At.Sub(w.began))
		}
	}
	return at
}

// number is how many jobs the set has, or -1 before anybody said it.
func (w *world) number() int {
	if taken := w.told().taken; len(taken) > 0 {
		return taken[len(taken)-1].jobs
	}
	return -1
}

func (w *world) last() beat {
	if beats := w.told().beats; len(beats) > 0 {
		return beats[len(beats)-1]
	}
	return beat{}
}

// sound ends the loop. Nothing of it is left at GitHub, and nothing was asked again there with
// no pause.
func (w *world) sound() {
	w.Helper()
	if _, err := w.ends(); err != nil {
		w.Errorf("the set was not left: %v", err)
	}
	for _, b := range w.github.Quiet() {
		if b.Rule == simulator.CallRepeated || b.Rule == simulator.SessionLeft {
			w.Error(b)
		}
	}
}

// answer is how a test answers a poll.
type answer = func(ctx context.Context) (githubactions.Update, error)

// gives answers a poll at once.
func gives(u githubactions.Update, err error) answer {
	return func(context.Context) (githubactions.Update, error) { return u, err }
}

// atItsEnd answers a poll as another room or the stop ends it.
func atItsEnd(u githubactions.Update) answer {
	return func(ctx context.Context) (githubactions.Update, error) {
		<-ctx.Done()
		return u, nil
	}
}

// talk is a session whose polls a test answers. The rest of it is a real one.
type talk struct {
	Session
	poll func(ctx context.Context, room int) (githubactions.Update, error)
}

func (s *talk) Poll(ctx context.Context, room int) (githubactions.Update, error) {
	return s.poll(ctx, room)
}

// answers has the first polls answered in turn, whatever session asks, and then by GitHub.
func (w *world) answers(polls ...answer) {
	open := w.loop.Open
	w.loop.Open = func(ctx context.Context, last error) (Session, error) {
		s, err := open(ctx, last)
		if err != nil {
			return nil, err
		}
		return &talk{s, func(ctx context.Context, room int) (githubactions.Update, error) {
			if len(polls) == 0 {
				return s.Poll(ctx, room)
			}
			next := polls[0]
			polls = polls[1:]
			return next(ctx)
		}}, nil
	}
}
