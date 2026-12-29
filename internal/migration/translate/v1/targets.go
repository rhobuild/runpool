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

// plannedProfile is a tier as the jobs of some targets asked for it, which is by one word, the name of its
// scale set. The new file has a profile for each.
type plannedProfile struct {
	tier, scaleSetName string
	at                 document.Value // where the file says the word, or the tier when it says none
	onGitHub           bool           // a target whose host GitHub runs has it
	name               string
	labels             []string
}

// targets gives each target what it had, by the same words. A tier becomes a profile for each word that
// it had, and not one with all of them: a set of an organization would then take the jobs of a repository
// that has a target of its own.
func (t *translator) targets(f *config.File) {
	var gateway engine.Limits
	if f.Network.UnsafePrivateNetworks {
		gateway = capsule.Gateway()
	}
	tiers, credentials := t.tiers(gateway), t.credentials()
	var planned []*plannedProfile
	offered := make([][]*plannedProfile, len(t.itemPaths("targets"))) // by each target, in the order of the file
	for i, target := range t.itemPaths("targets") {
		url := valueOr(t.source, target+".url", address.Address{}, address.Parse)
		if url.URL == "" {
			t.addInconsistent(t.values[target], "it has no url")
		}
		runnerGroup := valueOr(t.source, target+".runnerGroup", "", parseName)
		if runnerGroup == "" && url.Scope != address.Repository {
			runnerGroup = "Default"
			t.addNotice(t.values[target], "an organization or an enterprise says its runner group now, and `Default` is the one that GitHub gives when nobody does")
		}
		f.Targets = append(f.Targets, config.Target{
			URLs: []address.Address{url}, RunnerGroup: runnerGroup, Credential: credentials.nameFor(target, url.Host),
			CacheVolume: valueOr(t.source, target+".cache.enabled", false, parseBool),
		})
		for _, item := range t.itemPaths(target + ".tiers") {
			tier := valueOr(t.source, item+".tier", "", parseName)
			if _, is := tiers[tier]; !is {
				t.addInconsistent(t.values[item], "no tier has this id")
			}
			scaleSetName := valueOr(t.source, item+".scaleSetName", "runpool-"+tier, parseName)
			if slices.ContainsFunc(offered[i], func(p *plannedProfile) bool { return p.scaleSetName == scaleSetName }) {
				t.addInconsistent(t.values[item], "another tier of this target has this scaleSetName")
			}
			index := slices.IndexFunc(planned, func(p *plannedProfile) bool { return p.tier == tier && p.scaleSetName == scaleSetName })
			if index < 0 {
				index = len(planned)
				planned = append(planned, &plannedProfile{tier: tier, scaleSetName: scaleSetName, at: cmp.Or(t.values[item+".scaleSetName"], t.values[item+".tier"])})
			}
			profile := planned[index]
			profile.onGitHub = profile.onGitHub || address.GitHubRuns(url.Host)
			offered[i] = append(offered[i], profile)
		}
	}
	t.nameProfiles(planned)
	for _, p := range planned {
		profile := tiers[p.tier]
		profile.Name, profile.Labels = p.name, p.labels
		f.Profiles = append(f.Profiles, profile)
	}
	for i, profiles := range offered {
		for _, p := range profiles {
			f.Targets[i].Profiles = append(f.Targets[i].Profiles, p.name)
		}
	}
	f.Credentials = credentials.output
	t.rejectUnused("tiers", "targets[].tiers[].tier")
	t.rejectUnused("credentials", "targets[].credential")
	t.addNotice(cmp.Or(t.values["targets"], t.values[""]), "an entry lets in no public repository unless it says so, and each says unsafePublicRepositories: false. "+
		"One that is public needs true there, and no cacheVolume: the pull request of any stranger runs on this machine then")
	t.addNotice(cmp.Or(t.values["scheduling.parallelism"], t.values["tiers[0].parallelism"], t.values[""]),
		"no number limits how many jobs run at once now, neither of all nor of a tier, which had 1 when it said none: "+
			"as many run as fit beside the reserve, so raise the reserve to have fewer")
}

// nameProfiles gives each profile the word of its jobs, or a name of its own when no profile may have that
// one alone. The word is a label then, and the workflows stay as they are, or it has no place at all.
func (t *translator) nameProfiles(planned []*plannedProfile) {
	tiersByWord, used := map[string]int{}, map[string]bool{}
	for _, p := range planned {
		tiersByWord[p.scaleSetName]++
		used[p.scaleSetName] = true
	}
	for _, p := range planned {
		about, reason := labels.About(p.scaleSetName, t.architecture), ""
		switch {
		case about == labels.False:
			reason = "it is not true of this machine"
		case p.onGitHub && labels.GitHubs(p.scaleSetName):
			reason = "GitHub gives the jobs that ask for it to machines of its own"
		}
		p.name = p.scaleSetName
		switch {
		case reason != "":
			p.name = uniqueName("runpool-"+p.tier, used)
			t.addNotice(p.at, "no profile may have this word, since %s: the workflows that ask for it have to write %s in runs-on", reason, p.name)
		case about == labels.True, p.scaleSetName == labels.SelfHosted, len(p.scaleSetName) > labels.MaxProfile, tiersByWord[p.scaleSetName] > 1:
			p.name, p.labels = uniqueName("runpool-"+p.tier, used), []string{p.scaleSetName}
		}
	}
}

// uniqueName gives a name that is not among the used ones, and adds it to them. It is this one or begins as
// it does, and has at most the length of the name of a profile.
func uniqueName(name string, used map[string]bool) string {
	for n, end := 2, ""; ; n, end = n+1, fmt.Sprintf("-%d", n) {
		unique := strings.TrimRight(name[:min(len(name), labels.MaxProfile-len(end))], "-") + end
		if !used[unique] {
			used[unique] = true
			return unique
		}
	}
}
