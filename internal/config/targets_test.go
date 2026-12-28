// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"strings"
	"testing"
)

// TestWhoMayAskIsClear: the names that an entry has, its addresses and its volume.
func TestWhoMayAskIsClear(t *testing.T) {
	const (
		mixed     = "an entry has repositories, or organizations and enterprises, and line 8 has the other kind"
		noGroup   = "it is not here, and line 9 has an organization or an enterprise: the group says which of its repositories may ask"
		ofOne     = "a volume is of one repository, and line 9 has an organization or an enterprise"
		again     = "line 8 has this address already"
		spaced    = "it begins or ends with a space"
		strangers = "line 8 lets in public repositories, where the job of a stranger could leave files for the next one"
		sameGroup = "line 9 has this address already, with the same runner group"
	)
	const small = "credential: person, profiles: [small]"
	company := func(rest string) string {
		return changed(t, "profiles: [large]}\n", "profiles: [large]}\n  - {urls: [»https://github.com/Example-Company], credential: company, profiles: [small], "+rest+"}\n")
	}
	refusals(t, map[string]judged{
		"a profile that nobody has": {changed(t, "[small]", "[small, »smal]"), "targets[0].profiles[1]: no profile has this name"},
		"a profile with other capitals": {
			changed(t, "[small]", "[»Small]"), "targets[0].profiles[0]: line 5 has this name with other capitals: write it as it is there",
		},
		"a profile twice in an entry": {changed(t, "[small]", "[small, »small]"), "targets[0].profiles[1]: line 8 has it already"},
		"a profile that nobody offers": {
			changed(t, "name: large", "name: »large", "[large]", "[small]"), "profiles[1].name: no entry of targets offers this profile",
		},
		"a repository beside an organization": {
			changed(t, "example-person/app]", "example-person/app, »https://github.com/example-company]"), "targets[0].urls[1]: " + mixed,
		},
		"a repository beside an enterprise": {
			changed(t, "example-person/app]", "example-person/app, »https://github.com/enterprises/example]"), "targets[0].urls[1]: " + mixed,
		},
		"an organization beside a repository": {
			changed(t, "example-company]", "example-company, »https://github.com/example-person/site]"), "targets[1].urls[1]: " + strings.Replace(mixed, "8", "9", 1),
		},
		"an organization beside a repository, with no group and a volume": {
			changed(t, "example-company], runnerGroup: Deploy", "example-company, »https://github.com/example-person/site], cacheVolume: true"),
			"targets[1].urls[1]: " + strings.Replace(mixed, "8", "9", 1),
		},
		"an organization with no group": {changed(t, "- {urls: [https://github.com/example-company], runnerGroup: Deploy", "- »{urls: [https://github.com/example-company]"), "targets[1].runnerGroup: " + noGroup},
		"an enterprise with no group": {
			changed(t, "- {urls: [https://github.com/example-company], runnerGroup: Deploy", "- »{urls: [https://github.com/enterprises/example]"),
			"targets[1].runnerGroup: " + noGroup,
		},
		"a repository with a group": {
			changed(t, small, small+", runnerGroup: »Deploy"), "targets[0].runnerGroup: a repository has no runner groups, and line 8 has one",
		},
		"a repository twice in an entry": {
			changed(t, "example-person/app]", "example-person/app, »https://github.com/Example-Person/App]"), "targets[0].urls[1]: " + again,
		},
		"a repository in two entries": {
			changed(t, "profiles: [small]}\n", "profiles: [small]}\n  - {urls: [»https://github.com/example-person/app], "+small+"}\n"), "targets[1].urls[0]: " + again,
		},
		"a repository in three entries": {
			changed(t, "profiles: [small]}\n", "profiles: [small]}\n"+strings.Repeat("  - {urls: [»https://github.com/example-person/app], "+small+"}\n", 2)),
			"targets[1].urls[0]: " + again + "\ntargets[2].urls[0]: " + again,
		},
		"an organization twice with one group": {company("runnerGroup: deploy"), "targets[2].urls[0]: " + sameGroup},
		"an organization twice with one group that has two forms of a letter": {
			strings.Replace(company("runnerGroup: ΟΔΟΣ"), "Deploy", "οδος", 1), "targets[2].urls[0]: " + sameGroup,
		},
		"an organization twice with groups that are refused": {
			strings.Replace(company("runnerGroup: »'b '"), "Deploy, credential: company, profiles: [large]}\n  - {urls: [»", "»'a ', credential: company, profiles: [large]}\n  - {urls: [", 1),
			"targets[1].runnerGroup: " + spaced + "\ntargets[2].runnerGroup: " + spaced,
		},
		"a repository beside two of the other kind": {
			changed(t, "example-person/app]", "example-person/app, »https://github.com/example-company, https://github.com/example]"), "targets[0].urls[1]: " + mixed,
		},
		"a volume of an organization": {
			changed(t, "profiles: [large]", "profiles: [large], cacheVolume: »true"), "targets[1].cacheVolume: " + ofOne,
		},
		"a volume that a stranger can reach": {
			changed(t, small, small+", cacheVolume: »true, unsafePublicRepositories: true"),
			"targets[0].cacheVolume: " + strangers,
		},
		"a volume that a stranger can reach, of an address that is refused": {
			changed(t, "https://github.com/example-person/app", "»http://github.com/example-person/app", small, small+", cacheVolume: »true, unsafePublicRepositories: true"),
			"targets[0].urls[0]: its scheme has to be https\ntargets[0].cacheVolume: " + strangers,
		},
		"a volume that a stranger can reach, of two kinds": {
			changed(t, "example-person/app]", "example-person/app, »https://github.com/example-company]", small, small+", cacheVolume: »true, unsafePublicRepositories: true"),
			"targets[0].urls[1]: " + mixed + "\ntargets[0].cacheVolume: " + strangers,
		},
		"a volume and the strangers on lines of their own": {
			changed(t, "  - {urls: [https://github.com/example-person/app], "+small+"}\n",
				"  - urls: [https://github.com/example-person/app]\n    credential: person\n    profiles: [small]\n    cacheVolume: »true\n    unsafePublicRepositories: true\n"),
			"targets[0].cacheVolume: line 12 lets in public repositories, where the job of a stranger could leave files for the next one",
		},
		"a group and a volume that an entry cannot have": {
			changed(t, "runnerGroup: Deploy, credential: company, profiles: [large]", "credential: company, profiles: [large], cacheVolume: »true", "- {urls: [https://github.com/example-company]", "- »{urls: [https://github.com/example-company]"),
			"targets[1].runnerGroup: " + noGroup + "\ntargets[1].cacheVolume: " + ofOne,
		},
	})
	for name, file := range map[string]string{
		"an organization with two groups": strings.Replace(company("runnerGroup: Builders"), "»", "", 1),
		"an address and a group that read as another pair": strings.Replace(strings.Replace(company("runnerGroup: bc"),
			"»https://github.com/Example-Company", "https://github.com/a", 1), "example-company], runnerGroup: Deploy", "ab], runnerGroup: c", 1),
		"a volume that is not asked for": changed(t, "profiles: [large]", "profiles: [large], cacheVolume: false, unsafePublicRepositories: true"),
		"one address at two servers":     changed(t, "[https://github.com/example-company], runnerGroup: Deploy", "[https://github.example.com/example-person/app]"),
	} {
		t.Run(name, func(t *testing.T) { accepted(t, judged{file: file}) })
	}
}
