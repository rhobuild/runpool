// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/labels"
)

// oneWord takes a word that a workflow may write in runs-on.
func oneWord(text string) (string, error) {
	if fault := labels.Fault(text); fault != "" {
		return "", errors.New("it " + fault)
	}
	return text, nil
}

// profileName takes such a word for the name of a profile.
func profileName(text string) (string, error) {
	if fault := labels.ProfileFault(text); fault != "" {
		return "", errors.New("it " + fault)
	}
	return text, nil
}

// word is one of runs-on, and where the file has it.
type word struct {
	text  string
	field string
	place document.Place
}

// wording is what a workflow asks for a profile by, or for any of them.
type wording struct {
	name   word // with no text when there is none, or it was refused
	labels []word
	// github is the line of an address that asks for it and whose host GitHub runs,
	// or 0 when there is none.
	github int
}

// words gives what is said in runs-on to who judges it.
func (j judge) words() {
	one := func(v document.Value) word { return word{v.Text(), v.Field, v.Place} }
	many := func(all []document.Value) (words []word) {
		for _, v := range all {
			words = append(words, one(v))
		}
		return words
	}
	every, github := wording{labels: many(j.taken["everyProfile.labels"])}, map[string]int{}
	for i, t := range j.Targets {
		at := slices.IndexFunc(t.URLs, func(a address.Address) bool { return address.GitHubRuns(a.Host) })
		if at < 0 {
			continue
		}
		line := j.taken[item("targets", i)+".urls"][at].Place.Line
		every.github = cmp.Or(every.github, line)
		for _, profile := range t.Profiles {
			key := labels.Fold(profile) // Other capitals are told apart, and it is the same profile.
			github[key] = cmp.Or(github[key], line)
		}
	}
	var profiles []wording
	for i, p := range j.Profiles {
		asked := wording{labels: many(j.taken[item("profiles", i)+".labels"]), github: github[labels.Fold(p.Name)]}
		if name, is := j.once(item("profiles", i) + ".name"); is {
			asked.name = one(name)
		}
		profiles = append(profiles, asked)
	}
	judged := judgeWords(j.architecture, every, profiles)
	j.problems, j.Warnings = append(j.problems, judged.wrong...), append(j.Warnings, judged.warned...)
}

// judgeWords holds what is promised of a name, that it gets its profile and no other,
// and of a label, that it is true.
func judgeWords(architecture string, every wording, profiles []wording) *wordJudge {
	w := &wordJudge{machine: architecture, names: map[string]word{}}
	for _, p := range profiles {
		if p.name.text == "" {
			continue
		}
		if other, is := w.names[labels.Fold(p.name.text)]; is {
			w.refuse(p.name, "line %d has this name too, and a name gets one profile", other.place.Line)
		} else {
			w.names[labels.Fold(p.name.text)] = p.name
		}
		w.name(p.name, p.github)
	}
	ofAll := map[string]word{}
	for _, label := range every.labels {
		w.label(label, every.github, ofAll, nil)
	}
	for _, p := range profiles {
		own := map[string]word{}
		for _, label := range p.labels {
			w.label(label, p.github, own, ofAll)
		}
	}
	w.count(every, profiles)
	return w
}

type wordJudge struct {
	machine       string // its architecture
	names         map[string]word
	wrong, warned document.Problems
}

func (w *wordJudge) refuse(of word, what string, values ...any) {
	w.wrong = append(w.wrong, document.Problem{Place: of.place, Field: of.field, What: fmt.Sprintf(what, values...)})
}

func (w *wordJudge) warn(of word, what string, values ...any) {
	w.warned = append(w.warned, document.Problem{Place: of.place, Field: of.field, What: fmt.Sprintf(what, values...)})
}

// name refuses a word that is true of other machines too. GitHub gives a runner that
// is no scale set such words by itself: self-hosted, Linux and X64.
func (w *wordJudge) name(name word, github int) {
	switch {
	case labels.Fold(name.text) == labels.SelfHosted, labels.About(name.text, w.machine) == labels.True:
		w.refuse(name, "other runners have this word too, so it gets no profile alone: it may be a label")
	default:
		w.either(name, github)
	}
}

// label judges one of a list, of which seen has those before it and ofAll those that
// every profile has.
func (w *wordJudge) label(label word, github int, seen, ofAll map[string]word) {
	key := labels.Fold(label.text)
	other, is := ofAll[key]
	if !is {
		other, is = seen[key]
	}
	if is {
		w.refuse(label, "line %d has it already", other.place.Line)
	} else {
		seen[key] = label
	}
	if name, is := w.names[key]; is {
		w.refuse(label, "line %d has it as the name of a profile, which gets that one and no other", name.place.Line)
	}
	if key == labels.SelfHosted {
		w.warn(label, "a job that was written for other machines may come here, since every runner of one's own has this word")
	}
	w.either(label, github)
}

// either judges what a name and a label have in common.
func (w *wordJudge) either(one word, github int) {
	switch {
	case labels.About(one.text, w.machine) == labels.False:
		w.refuse(one, "it is not true of this machine, which has linux and %s", cmp.Or(labels.Architecture(w.machine), w.machine))
	case github == 0:
	case labels.GitHubs(one.text):
		w.refuse(one, "GitHub has this label for machines of its own, which serve the address on line %d too and get the jobs that ask for it alone: use another word", github)
	case labels.LooksLikeGitHubs(one.text):
		w.warn(one, "it begins as the labels of GitHub's own machines, which serve the address on line %d too: it may be one of them some day", github)
	}
}

// count tells of the first word that is too many: of what every profile has, once.
func (w *wordJudge) count(every wording, profiles []wording) {
	const beside = labels.MaxWords - 1 // the name
	over := func(all []word, most int) bool {
		if len(all) > most {
			w.refuse(all[most], "a profile has at most %d words, with its name and those of everyProfile, and this is one more", labels.MaxWords)
		}
		return len(all) > most
	}
	if over(every.labels, beside) {
		return
	}
	for _, p := range profiles {
		over(p.labels, beside-len(every.labels))
	}
}
