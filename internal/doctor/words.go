// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package doctor

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/labels"
)

// theLabels is what a finding about the words of runs-on is about.
const theLabels = "the labels"

// words tells what a job gets by the labels of a file, where nothing is refused since it may be what the
// operator wants. The name of a profile gets that one alone.
func words(f *config.File, architecture string, tell func(Finding)) {
	for _, some := range together(f) {
		verdict, says := Good, fmt.Sprintf("a job that asks for %s alone gets any of %s", strings.Join(some.labels, " or "), some.names)
		if private := opens(some.profiles, f.Network.UnsafePrivateNetworks); private != "" {
			verdict, says = Warning, says+", and "+private+". To keep such a job away from there, take the label from that profile: "+
				"one of everyProfile goes in each of the others instead"
		}
		tell(Finding{verdict, theLabels, says})
	}
	ofTheMachine(f.Profiles, architecture, tell)
}

// shared are labels that alone get any of the same profiles.
type shared struct {
	labels   []string
	profiles []config.Profile
	names    string
}

// together gives the labels by which some address of the file gets any of several profiles.
func together(f *config.File) (all []shared) {
	at, key := map[string][]labels.Set{}, strings.ToLower
	for _, t := range f.Targets {
		for _, p := range f.Profiles {
			if slices.Contains(t.Profiles, p.Name) {
				for _, a := range t.URLs {
					at[key(a.URL)] = append(at[key(a.URL)], labels.Set{Profile: p.Name, Labels: p.Labels})
				}
			}
		}
	}
	for _, t := range f.Targets {
		for _, a := range t.URLs {
			sets := slices.Clone(at[key(a.URL)])
			if a.Repository != "" { // GitHub gives its jobs to the sets of its organization too.
				sets = append(sets, at[key("https://"+a.Host+"/"+a.Owner)]...)
			}
			for _, one := range labels.Alone(sets) {
				some := shared{}
				for _, p := range f.Profiles {
					if slices.ContainsFunc(one.Sets, func(s labels.Set) bool { return s.Profile == p.Name }) {
						some.profiles, some.names = append(some.profiles, p), strings.TrimPrefix(some.names+", "+p.Name, ", ")
					}
				}
				i := slices.IndexFunc(all, func(other shared) bool { return other.names == some.names })
				if i < 0 {
					i, all = len(all), append(all, some)
				}
				if !slices.Contains(all[i].labels, one.Label) {
					all[i].labels = append(all[i].labels, one.Label)
				}
			}
		}
	}
	return all
}

// opens says which of some profiles lets its jobs into a range that another of them does not, or nothing when
// all of them open the same. A wider range opens all that is in it but the machine itself, and so does the
// option that opens the private networks to every job: only who names what is of the machine reaches it.
func opens(some []config.Profile, private bool) string {
	var each []string
	for _, p := range some {
		for _, r := range p.AllowPrivateCIDRs {
			named, open := true, true // by each of them
			for _, other := range some {
				named = named && slices.Contains(other.AllowPrivateCIDRs, r)
				open = open && (private && r.Addr().IsPrivate() || egress.Covers(other.AllowPrivateCIDRs, r).IsValid())
			}
			switch {
			case named:
			case open:
				each = append(each, fmt.Sprintf("%s reaches %s also where that is this machine or a network of its engine", p.Name, r))
			default:
				each = append(each, fmt.Sprintf("%s reaches %s", p.Name, r))
			}
		}
	}
	return strings.Join(each, ", and ")
}

// ofTheMachine tells of the words that are true of the whole machine, its system and its architecture. A
// job that writes one beside a name gets nobody when that profile has not got the word.
func ofTheMachine(profiles []config.Profile, architecture string, tell func(Finding)) {
	holds := func(word string) func(config.Profile) bool {
		return func(p config.Profile) bool { return labels.Set{Labels: p.Labels}.Holds([]string{word}) }
	}
	told := map[string]bool{}
	for _, p := range profiles {
		for _, word := range p.Labels {
			if labels.About(word, architecture) != labels.True || told[labels.Fold(word)] {
				continue
			}
			told[labels.Fold(word)] = true
			if i := slices.IndexFunc(profiles, func(p config.Profile) bool { return !holds(word)(p) }); i >= 0 {
				tell(Finding{Warning, theLabels, fmt.Sprintf("%s is true of the whole machine, and a job that asks for [%s, %s] gets nobody: its place is everyProfile",
					word, profiles[i].Name, word)})
			}
		}
	}
	if len(told) == 0 {
		tell(Finding{Good, theLabels, fmt.Sprintf("none is the system or the architecture of this machine. For workflows that ask for those too give them to every profile, beside what "+
			"everyProfile has already\neveryProfile: {labels: [linux, %s]}", cmp.Or(labels.Architecture(architecture), architecture))})
	}
}
