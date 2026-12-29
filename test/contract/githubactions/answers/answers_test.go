// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package answers_test asks the real GitHub each question of the package
// questions, in the test organization, and tells what it answered.
package answers_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/questions"
	"github.com/rhobuild/runpool/v2/test/summary"
)

// whole is the variable that asks for the rounds of an answer that decides.
const whole = "RUNPOOL_CONTRACT_WHOLE"

const (
	// asking is the time for every question, and clearing the one to remove what they
	// made. Both are under the limit that `go tool check answers` gives the suite, since
	// a suite that reaches its limit removes nothing.
	asking   = 80 * time.Minute
	clearing = 5 * time.Minute
)

// TestTheAnswersOfGitHub fails with an answer that does not hold, and says what
// Runpool does then. The questions are asked side by side while the rounds that go at once
// are no more than questions.Lanes.
func TestTheAnswersOfGitHub(t *testing.T) {
	app, err := live.Given()
	if errors.Is(err, live.ErrNoApp) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	at, err := app.Open(t.Context(), live.Every)
	if err != nil {
		t.Fatalf("the test organization is not as it has to be: %v", err) // of the REST API, whose errors name nothing
	}
	t.Cleanup(func() {
		ctx, done := context.WithTimeout(context.Background(), clearing) // the one of the test has ended
		defer done()
		if err := at.Clear(ctx); err != nil {
			t.Error(at.Public(err.Error()))
		}
	})
	ctx, done := context.WithTimeout(t.Context(), asking)
	defer done()
	lanes := make(chan struct{}, questions.Lanes)
	var asked sync.WaitGroup
	defer asked.Wait() // before the time of the questions is over
	for _, q := range questions.All {
		rounds := q.Short
		if os.Getenv(whole) == "true" {
			rounds = q.Whole
		}
		if rounds == 0 {
			summary.Tell(t, "**%s: not asked**, since it is only asked as many times as it takes to decide. %s", q.Name, q.Asks)
			continue
		}
		for range q.Lanes {
			lanes <- struct{}{}
		}
		asked.Go(func() {
			t.Run(q.Name, func(t *testing.T) { tell(ctx, t, at, q, rounds) })
			for range q.Lanes {
				<-lanes
			}
		})
	}
}

// tell asks a question and tells its answer. It fails when that does not hold.
func tell(ctx context.Context, t *testing.T, at *live.Place, q questions.Question, rounds int) {
	begun := time.Now()
	answer, err := q.Ask(ctx, at, rounds)
	if err != nil {
		t.Fatal(at.Public(err.Error()))
	}
	verdict := "yes"
	if !answer.Holds {
		verdict = "no"
		t.Errorf("no: %s Then: %s", q.Asks, q.Else)
	}
	summary.Tell(t, "**%s: %s**, in %d rounds and %s. %s", q.Name, verdict, rounds, time.Since(begun).Round(time.Second), q.Asks)
	for _, seen := range answer.Saw {
		summary.Tell(t, "%s: %s", q.Name, seen)
	}
	for _, err := range answer.Amiss {
		summary.Tell(t, "%s, beside its answer: %s", q.Name, strings.ReplaceAll(at.Public(err.Error()), "\n", "; "))
	}
}
