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

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

var formsOfALabel = Question{
	Name: "forms-of-a-label",
	Asks: "GitHub takes each form of a label and of a name that the configuration and Runpool may write, gives it back equal but for its " +
		"case, and sends a job by each label.",
	Else:  "The configuration refuses the form that GitHub does not take, or that a job does not reach.",
	Whole: 1, Short: 1, Lanes: 1,
	ask: func(ctx context.Context, at place.Place, rounds, lanes int) (Answer, error) {
		return judged(ctx, at, rounds, lanes, func(ctx context.Context, r *round) ([]shape, error) {
			shapes, err := writeForms(ctx, r, everyForm())
			if err != nil {
				shapes = slices.DeleteFunc(shapes, shape.right)
			}
			return shapes, r.despite(err, len(shapes) > 0)
		}, judgeForms)
	},
}

// form is a set with labels or a name of a form, and what its jobs ask for.
type form struct {
	told   string
	name   string
	labels []string
	jobs   [][]string
}

// everyForm has a set for each form, so that one which GitHub refuses says nothing of the
// others. A word that others may use has one beside it that nobody else has.
func everyForm() []form {
	alone := func(told, label string) form {
		return form{told, word(), []string{label}, [][]string{{label}}}
	}
	long := word()
	long += strings.Repeat("a", labels.MaxLength-len(long))
	arm, own, named := word(), word(), word()
	most := form{told: fmt.Sprintf("%d labels", labels.MaxWords), name: word()}
	for range labels.MaxWords {
		label := word()
		most.labels, most.jobs = append(most.labels, label), append(most.jobs, []string{label})
	}
	name := labels.Name{Profile: long, Architecture: "ARM64", Instance: "0123abcd", Number: 9_999_999_999}.String()
	return []form{
		alone("a label with capitals", "Runpool-A"+word()),
		alone("a label with a dot", word()+".5"),
		alone("a label with an underscore", word()+"_a"),
		alone(fmt.Sprintf("a label of %d characters", len(long)), long),
		{"ARM64, asked for as ARM64 and as arm64", word(), []string{arm, "ARM64"}, [][]string{{arm, "ARM64"}, {arm, "arm64"}}},
		{labels.SelfHosted, word(), []string{own, labels.SelfHosted}, [][]string{{own, labels.SelfHosted}}},
		most,
		{fmt.Sprintf("a set with a name of %d characters", len(name)), name, []string{named}, [][]string{{named}}},
	}
}

// outcome is what GitHub made of a form.
type outcome int

const (
	refused  outcome = iota // it made nothing
	unlisted                // it made it, and lists none of that name
	altered                 // it gives it back as another
	equal                   // it gives it back so, but for its case
)

// shape is a form with its outcome, and how many of its jobs went to its set alone.
type shape struct {
	told          string
	is            outcome
	jobs, reached int
}

func (s shape) right() bool { return s.is == equal && s.reached == s.jobs }

// judgeForms holds when GitHub gave every form of each round back equal, and sent each of its
// jobs to it.
func judgeForms(all [][]shape) Answer {
	answer := Answer{Holds: true}
	for _, one := range slices.Concat(all...) {
		answer.Holds = answer.Holds && one.right()
		answer.Saw = append(answer.Saw, one.told+": "+one.say())
	}
	return answer
}

func (s shape) say() string {
	said := map[outcome]string{
		refused:  "GitHub refused it",
		unlisted: "it was taken, and GitHub lists none of that name",
		altered:  "it was taken, and given back as another",
		equal:    "it was taken, and given back as it was",
	}[s.is]
	if s.jobs > 0 {
		said += fmt.Sprintf(", and %d of its %d jobs went to its set", s.reached, s.jobs)
	}
	return said
}

// writeForms makes the set of each form, reads it, and sends its jobs. With an error it gives
// the shapes that it knew by then.
func writeForms(ctx context.Context, r *round, forms []form) ([]shape, error) {
	c := newCrew(r)
	var shapes []shape
	var jobs []errand
	var of []int // the shape of each job
	for _, one := range forms {
		l, err := c.add(ctx, offer{at: here, name: one.name, labels: one.labels})
		if errors.Is(err, place.ErrRefused) {
			shapes = append(shapes, shape{told: one.told, is: refused})
			continue
		}
		if err != nil {
			return shapes, fmt.Errorf("%s: %w", one.told, err)
		}
		is, err := l.client.GetRunnerScaleSetByID(ctx, l.set)
		if err != nil {
			return shapes, fmt.Errorf("%s: %w", one.told, err)
		}
		made := shape{told: one.told, is: altered}
		if asWritten(one, is) {
			made.is = equal
		}
		for _, asks := range one.jobs {
			jobs = append(jobs, errand{told: one.told, asks: place.RunsOn{Labels: asks}, to: []int{len(c.lines) - 1}})
			of = append(of, len(shapes))
		}
		shapes = append(shapes, made)
	}
	if len(jobs) == 0 {
		return nil, errors.New("GitHub refused every form, so it says nothing of one")
	}
	runner, err := nameARunner(ctx, r, c.lines[0].set)
	if err != nil {
		return shapes, err
	}
	shapes = append(shapes, runner)
	given, err := c.share(ctx, jobs)
	for job, sets := range given {
		form := &shapes[of[job]]
		form.jobs++
		if len(sets) > 0 && !jobs[job].wrong(sets) {
			form.reached++
		}
	}
	return shapes, err
}

// asWritten says whether GitHub gives a set back as it was asked for, but for the case and
// the order of its labels.
func asWritten(asked form, is *scaleset.RunnerScaleSet) bool {
	var has []string
	for _, label := range is.Labels {
		has = append(has, label.Name)
	}
	return labels.Fold(is.Name) == labels.Fold(asked.name) &&
		labels.Set{Labels: has}.Holds(asked.labels) && labels.Set{Labels: asked.labels}.Holds(has)
}

// nameARunner registers a runner with the longest name that Runpool gives to one.
func nameARunner(ctx context.Context, r *round, set int) (shape, error) {
	name := labels.Runner(strings.Repeat("a", labels.MaxLength), "0123", [5]byte([]byte(rand.Text())))
	made := shape{told: fmt.Sprintf("a runner with a name of %d characters", len(name))}
	is, err := r.Runner(ctx, here, set, name)
	switch {
	case errors.Is(err, place.ErrRefused):
		return made, nil
	case err != nil:
		return made, fmt.Errorf("%s: %w", made.told, err)
	case is == nil:
		made.is = unlisted
	case labels.Fold(is.Name) != labels.Fold(name):
		made.is = altered
	default:
		made.is = equal
	}
	return made, nil
}
