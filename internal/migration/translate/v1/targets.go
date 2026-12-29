// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package v1

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/labels"
)

// asked is a tier as the jobs of some targets asked for it, which is by one word.
type asked struct {
	tier, word string
	at         document.Value // where the file says the word, or the tier when it says none
	github     bool           // a target whose host GitHub runs has it
	name       string
	labels     []string
}

// targets gives each target what it had, by the same words. A tier becomes a profile for each word that
// it had, and not one with all of them: a set of an organization would then take the jobs of a repository
// that has a target of its own.
func (t *translation) targets(f *config.File) {
	var beside engine.Limits
	if f.Network.UnsafePrivateNetworks {
		beside = capsule.Gateway()
	}
	tiers, credentials := t.tiers(beside), t.credentials()
	var all []*asked
	offered := make([][]*asked, len(t.items("targets")))
	for i, of := range t.items("targets") {
		a := says(t.old, of+".url", address.Address{}, address.Parse)
		if a.URL == "" {
			t.lacks(t.given[of], "it has no url")
		}
		group := says(t.old, of+".runnerGroup", "", name)
		if group == "" && a.Scope != address.Repository {
			group = "Default"
			t.tell(t.given[of], "an organization or an enterprise says its runner group now, and `Default` is the one that GitHub gives when nobody does")
		}
		f.Targets = append(f.Targets, config.Target{
			URLs: []address.Address{a}, RunnerGroup: group, Credential: credentials.of(of, a.Host), CacheVolume: says(t.old, of+".cache.enabled", false, yes),
		})
		for _, set := range t.items(of + ".tiers") {
			tier := says(t.old, set+".tier", "", name)
			if _, is := tiers[tier]; !is {
				t.lacks(t.given[set], "no tier has this id")
			}
			word := says(t.old, set+".scaleSetName", "runpool-"+tier, name)
			if slices.ContainsFunc(offered[i], func(one *asked) bool { return one.word == word }) {
				t.lacks(t.given[set], "another tier of this target has this scaleSetName")
			}
			at := slices.IndexFunc(all, func(one *asked) bool { return one.tier == tier && one.word == word })
			if at < 0 {
				at = len(all)
				all = append(all, &asked{tier: tier, word: word, at: cmp.Or(t.given[set+".scaleSetName"], t.given[set+".tier"])})
			}
			all[at].github = all[at].github || address.GitHubRuns(a.Host)
			offered[i] = append(offered[i], all[at])
		}
	}
	t.name(all)
	for _, one := range all {
		p := tiers[one.tier]
		p.Name, p.Labels = one.name, one.labels
		f.Profiles = append(f.Profiles, p)
	}
	for i, some := range offered {
		for _, one := range some {
			f.Targets[i].Profiles = append(f.Targets[i].Profiles, one.name)
		}
	}
	f.Credentials = credentials.sent
	t.unused("tiers", "targets[].tiers[].tier")
	t.unused("credentials", "targets[].credential")
	t.tell(cmp.Or(t.given["targets"], t.given[""]), "an entry lets in no public repository unless it says so, and each says unsafePublicRepositories: false. "+
		"One that is public needs true there, and no cacheVolume: the pull request of any stranger runs on this machine then")
	t.tell(cmp.Or(t.given["scheduling.parallelism"], t.given["tiers[0].parallelism"], t.given[""]),
		"no number limits how many jobs run at once now, neither of all nor of a tier, which had 1 when it said none: "+
			"as many run as fit beside the reserve, so raise the reserve to have fewer")
}

// name gives each profile the word of its jobs, or a name of its own when no profile may have that one
// alone. The word is a label then, and the workflows stay as they are, or it has no place at all.
func (t *translation) name(all []*asked) {
	tiers, taken := map[string]int{}, map[string]bool{}
	for _, one := range all {
		tiers[one.word]++
		taken[one.word] = true
	}
	for _, one := range all {
		about, why := labels.About(one.word, t.architecture), ""
		switch {
		case about == labels.False:
			why = "it is not true of this machine"
		case one.github && labels.GitHubs(one.word):
			why = "GitHub gives the jobs that ask for it to machines of its own"
		}
		one.name = one.word
		switch {
		case why != "":
			one.name = free("runpool-"+one.tier, taken)
			t.tell(one.at, "no profile may have this word, since %s: the workflows that ask for it have to write %s in runs-on", why, one.name)
		case about == labels.True, one.word == labels.SelfHosted, len(one.word) > labels.MaxProfile, tiers[one.word] > 1:
			one.name, one.labels = free("runpool-"+one.tier, taken), []string{one.word}
		}
	}
}

// free gives a name that nothing has, which is this one or begins as it does, and takes it. It has at
// most the length of the name of a profile.
func free(name string, taken map[string]bool) string {
	for n, end := 2, ""; ; n, end = n+1, fmt.Sprintf("-%d", n) {
		one := strings.TrimRight(name[:min(len(name), labels.MaxProfile-len(end))], "-") + end
		if !taken[one] {
			taken[one] = true
			return one
		}
	}
}
