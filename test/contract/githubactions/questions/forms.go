// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

var formsOfALabel = Question{
	Name: "forms-of-a-label",
	Asks: "GitHub takes each form of a label and of a name that the configuration and Runpool may write, gives it back equal but for its " +
		"case, and sends a job by each label.",
	Else: "The configuration refuses the form that GitHub does not take, or that a job does not reach. When a name of a set is too long, " +
		"it takes shorter names of profiles.",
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
	parts  labels.Name // of a name that Runpool makes of them
}

// begins is how the longest profile does: with a digit first, and with each other character that
// a profile may have and the rest of a name may lack.
const begins = "5A_."

var longestProfile = begins + strings.Repeat("a", labels.MaxProfile-len(begins))

// everyForm has a set for each form, so that one which GitHub refuses says nothing of the
// others. A word that others may use has one beside it that nobody else has.
func everyForm() []form {
	alone := func(told, label string) form {
		return form{told: told, name: word(), labels: []string{label}, jobs: [][]string{{label}}}
	}
	long := word()
	long += strings.Repeat("a", labels.MaxLength-len(long))
	arm, own, named := word(), word(), word()
	most := form{told: fmt.Sprintf("%d labels", labels.MaxWords), name: word()}
	for range labels.MaxWords {
		label := word()
		most.labels, most.jobs = append(most.labels, label), append(most.jobs, []string{label})
	}
	parts := labels.Name{Profile: longestProfile, Architecture: labels.ARM64, Instance: digits(), Number: 99_999_999}
	name := parts.String()
	return []form{
		alone("a label with capitals", "Runpool-A"+word()),
		alone("a label with a digit first and a hyphen last", "5"+word()+"-"),
		alone("a label with a dot", word()+".5"),
		alone("a label with an underscore", word()+"_a"),
		alone(fmt.Sprintf("a label of %d characters", len(long)), long),
		{told: "ARM64, asked for as ARM64 and as arm64", name: word(), labels: []string{arm, "ARM64"}, jobs: [][]string{{arm, "ARM64"}, {arm, "arm64"}}},
		{told: labels.SelfHosted, name: word(), labels: []string{own, labels.SelfHosted}, jobs: [][]string{{own, labels.SelfHosted}}},
		most,
		{told: fmt.Sprintf("a set with a name of %d characters", len(name)), name: name, labels: []string{named}, jobs: [][]string{{named}}, parts: parts},
	}
}

// digits are those of an instance that nobody else has.
func digits() string {
	var random [4]byte
	_, _ = rand.Read(random[:]) // it never fails
	return hex.EncodeToString(random[:])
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
	more          string // what else was seen of it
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
	return said + s.more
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
			r.amiss = append(r.amiss, fmt.Errorf("%s: %w", one.told, err))
			more, err := longest(ctx, r, one.parts)
			shapes = append(shapes, shape{told: one.told, is: refused, more: more})
			if err != nil {
				return shapes, fmt.Errorf("%s: %w", one.told, err)
			}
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

// longest looks for the longest name of a set that GitHub takes, once it refused one: the same
// with a shorter profile that begins as it does. The limit of a profile, labels.MaxProfile,
// follows from it. When it takes none, what it refuses is not the length. It has nothing to say
// of a form that is not such a name.
func longest(ctx context.Context, r *round, refused labels.Name) (string, error) {
	profile := refused.Profile
	if profile == "" {
		return "", nil
	}
	name := func(more int) string {
		refused.Profile = profile[:len(begins)+more]
		return refused.String()
	}
	var lost error
	taken := sort.Search(len(profile)-len(begins), func(more int) bool {
		if lost != nil {
			return true
		}
		_, err := r.Set(ctx, here, place.Set{Name: name(more), Labels: []string{word()}})
		if err != nil && !errors.Is(err, place.ErrRefused) {
			lost = err
		}
		return err != nil
	})
	switch {
	case lost != nil:
		return "", lost
	case taken == 0:
		return fmt.Sprintf(", and one of %d too", len(name(0))), nil
	}
	return fmt.Sprintf(", and the longest that it takes has %d", len(name(taken-1))), nil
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
	name := labels.Runner(longestProfile, "0123", [5]byte([]byte(rand.Text())))
	made := shape{told: fmt.Sprintf("a runner with a name of %d characters", len(name))}
	is, err := r.Runner(ctx, here, set, name)
	switch {
	case errors.Is(err, place.ErrRefused):
		r.amiss = append(r.amiss, fmt.Errorf("%s: %w", made.told, err))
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
