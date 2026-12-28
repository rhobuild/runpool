// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"strings"
	"testing"
)

// TestWhoMayAskIsClear: the names that an entry has, its addresses and its volume.
func TestWhoMayAskIsClear(t *testing.T) {
	const small = "credential: person, profiles: [small]"
	company := func(rest string) string {
		return changed(t, "profiles: [large]}\n", "profiles: [large]}\n  - {urls: [»https://github.com/Example-Company], credential: company, profiles: [small], "+rest+"}\n")
	}
	refusals(t, map[string]judged{
		"a profile that nobody has":   {changed(t, "[small]", "[small, »smal]"), "targets[0].profiles[1]: no profile has this name"},
		"a profile twice in an entry": {changed(t, "[small]", "[small, »small]"), "targets[0].profiles[1]: line 8 has it already"},
		"a profile that nobody offers": {
			changed(t, "name: large", "name: »large", "[large]", "[small]"), "profiles[1].name: no entry of targets offers this profile",
		},
		"a repository beside organizations": {
			changed(t, "example-person/app]", "example-person/app, »https://github.com/example-company, https://github.com/example]"),
			"targets[0].urls[1]: an entry has repositories, or organizations and enterprises, and line 8 has the other kind",
		},
		"an organization with no group": {
			changed(t, "- {urls: [https://github.com/example-company], runnerGroup: Deploy", "- »{urls: [https://github.com/example-company]"),
			"targets[1].runnerGroup: it is not here, and line 9 has an organization or an enterprise: the group says which of its repositories may ask",
		},
		"a repository with a group": {
			changed(t, small, small+", runnerGroup: »Deploy"), "targets[0].runnerGroup: a repository has no runner groups, and line 8 has one",
		},
		"a repository twice in an entry": {
			changed(t, "example-person/app]", "example-person/app, »https://github.com/Example-Person/App]"), "targets[0].urls[1]: line 8 has this address already",
		},
		"an organization twice with one group": {
			company("runnerGroup: deploy"), "targets[2].urls[0]: line 9 has this address already, with the same runner group",
		},
		"a volume of an organization": {
			changed(t, "profiles: [large]", "profiles: [large], cacheVolume: »true"),
			"targets[1].cacheVolume: a volume is of one repository, and line 9 has an organization or an enterprise",
		},
		"a volume that a stranger can reach": {
			changed(t, small, small+", cacheVolume: »true, unsafePublicRepositories: true"),
			"targets[0].cacheVolume: line 8 lets in public repositories, where the job of a stranger could leave files for the next one",
		},
	})
	for name, file := range map[string]string{
		"an organization with two groups": strings.Replace(company("runnerGroup: Builders"), "»", "", 1),
		"one address at two servers":      changed(t, "[https://github.com/example-company], runnerGroup: Deploy", "[https://github.example.com/example-person/app]"),
	} {
		t.Run(name, func(t *testing.T) { accepted(t, judged{file: file}) })
	}
}
