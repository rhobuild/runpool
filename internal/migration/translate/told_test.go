// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package translate

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/config/document"
)

// TestWhatChangedIsToldByItsLine, and what was meant is what the new file has.
func TestWhatChangedIsToldByItsLine(t *testing.T) {
	const github, other = "{id: app, url: https://github.com/example-company/app,", "{id: app, url: https://github.example.com/tools/app,"
	for name, one := range map[string]struct {
		text string
		look []string // the line and the field of each
		has  []string // lines of the new file, in their order
	}{
		"a longer job":               {changed(t, "{id: standard}", "{id: standard, jobTimeout: 168h}"), []string{"9 tiers[0].jobTimeout"}, []string{"jobTimeout: 120h"}},
		"a history with no end":      {silent + "retention: {leaseHistory: 0}\n", []string{"10 retention.leaseHistory"}, []string{"maxAge: 87600h"}},
		"a size with no end":         {silent + "cache: {global: {maxManagedBytes: 4000000TiB}}\n", []string{"10 cache.global.maxManagedBytes"}, []string{"maxSize: 1024TiB"}},
		"the larger of two reserves": {silent + "cache: {global: {softEmergencyFreeBytes: 50GiB}}\n", []string{"10 cache.global.softEmergencyFreeBytes"}, []string{"freeDisk: 50GiB"}},
		"no runner group":            {changed(t, "example-company/app", "example-company"), []string{"5 targets[0]"}, []string{"runnerGroup: Default"}},
		"a word of GitHub": {changed(t, "{tier: standard}", "{tier: standard, scaleSetName: ubuntu-latest}"), []string{"5 targets[0].tiers[0].scaleSetName"},
			[]string{"- name: runpool-standard", "cpu: 2", "- runpool-standard"}},
		"where GitHub has no machines": {changed(t, github, other, "{tier: standard}", "{tier: standard, scaleSetName: ubuntu-latest}"), nil, []string{"- name: ubuntu-latest", "- ubuntu-latest"}},
		"a word that is false":         {changed(t, "{tier: standard}", "{tier: standard, scaleSetName: windows}"), []string{"5 targets[0].tiers[0].scaleSetName"}, []string{"- name: runpool-standard", "cpu: 2"}},
		"an image": {changed(t, "{id: standard}", "{id: standard, capsuleImage: 'ci@sha256:"+strings.Repeat("0", 64)+"'}"), []string{"9 tiers[0].capsuleImage"},
			[]string{"- name: runpool-standard", "cpu: 2", "memory: 4GiB", "swap: 0B", "pids: 1024", "jobTimeout: 8h", ""}},
		"a secret of a variable, beside a file with its name": {changed(t, "tokenFile: /run/secrets/runpool/github", "tokenEnv: TOKEN", "credentials:\n", "credentials:\n  - {id: other, tokenFile: /opt/github}\n",
			"targets:\n", "targets:\n  - {id: site, url: https://github.com/example-company/site, credential: other, tiers: [{tier: standard}]}\n"),
			[]string{"9 credentials[1].tokenEnv"}, []string{"githubTokenFile: /opt/github", "githubTokenFile: /run/secrets/runpool/github-2"}},
		"a word that GitHub has for one host of two": {changed(t, "{tier: standard}", "{tier: standard, scaleSetName: ubuntu-latest}",
			"credentials:\n", "  - {id: site, url: https://github.example.com/tools/app, credential: other, tiers: [{tier: standard, scaleSetName: ubuntu-latest}]}\ncredentials:\n  - {id: other, tokenFile: /opt/other}\n"),
			[]string{"5 targets[0].tiers[0].scaleSetName"}, []string{"- name: runpool-standard", "- runpool-standard", "- runpool-standard"}},
		"a token for two hosts": {changed(t, "targets:\n", "targets:\n  - "+other+" credential: github, tiers: [{tier: standard}]}\n", "{id: app, url: https://github.com", "{id: site, url: https://github.com"),
			[]string{"6 targets[1].credential"}, []string{"credential: github", "credential: github-2", "- name: github", "githubTokenFile: /run/secrets/runpool/github", "- name: github-2", "githubTokenFile: /run/secrets/runpool/github-2"}},
		"an App for two hosts": {changed(t, "targets:\n", "targets:\n  - "+other+" credential: github, tiers: [{tier: standard}]}\n", "{id: app, url: https://github.com", "{id: site, url: https://github.com",
			"tokenFile: /run/secrets/runpool/github", "type: github_app, clientID: a, installationID: 1, privateKeyFile: /opt/keys/github"),
			[]string{"6 targets[1].credential"}, []string{"- name: github", "privateKeyFile: /opt/keys/github", "- name: github-2", "privateKeyFile: /opt/keys/github-2"}},
		"a file that a group reads": {changed(t, "{id: github,", "{id: github, filePermissions: allow-group-read,"), []string{"7 credentials[0].filePermissions"}, []string{"unsafeFilePermissions: true"}},
		"a file of anybody":         {changed(t, "{id: github,", "{id: github, filePermissions: ignore-mode-and-owner,"), nil, []string{"unsafeFilePermissions: true"}},
		// The gateway takes 0.5 processors, 128 MiB and 128 processes, which the job had.
		"no gateway": {silent + "network: {profile: unsafe-open-egress}\n", []string{"10 network.profile", "10 network.profile"},
			[]string{"cpu: 2.5", "memory: 4224MiB", "pids: 1152", "unsafePrivateNetworks: true"}},
		"no gateway, and less than a job needs": {changed(t, "{id: standard}", "{id: standard, resources: {cpu: '0.25', memory: 100MiB, pids: 50}}") + "network: {profile: unsafe-open-egress}\n",
			[]string{"9 tiers[0].resources.cpu", "9 tiers[0].resources.memory", "9 tiers[0].resources.pids", "10 network.profile", "10 network.profile"},
			[]string{"cpu: 1", "memory: 640MiB", "pids: 384"}},
		"what is denied and allowed": {silent + "network: {allowPrivateCIDRs: [10.0.8.0/24], denyCIDRs: [10.0.8.0/23, 10.0.8.0/25, 10.0.7.0/24]}\n",
			[]string{"10 network.allowPrivateCIDRs", "10 network.denyCIDRs[0]", "10 network.denyCIDRs[1]"}, []string{"- 10.0.8.0/24", "- 10.0.9.0/24", "- 10.0.7.0/24"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, of, _ := both(t, one.text)
			var look []string
			for _, p := range of.Look {
				// What every file gets: how many jobs run at once, by which ports, and that no repository is public.
				if !slices.Contains([]string{"", "network", "targets"}, p.Field) {
					look = append(look, fmt.Sprintf("%d %s", p.Place.Line, p.Field))
				}
			}
			if !slices.Equal(look, one.look) {
				t.Errorf("it tells\n%v\nand has to tell %q", of.Look, one.look)
			}
			left := strings.Split(string(of.File), "\n")
			for _, line := range one.has {
				at := slices.IndexFunc(left, func(other string) bool { return strings.TrimSpace(other) == line })
				if at < 0 {
					t.Fatalf("the new file has no %q in its place:\n%s", line, of.File)
				}
				left = left[at+1:]
			}
		})
	}
}

// TestTheCommandsForASecretLoseNone: a person types them with sudo, in the folder that has the others.
func TestTheCommandsForASecretLoseNone(t *testing.T) {
	_, of, _ := both(t, changed(t, "tokenFile: /run/secrets/runpool/github", "tokenEnv: TOKEN"))
	const typed = ": sudo touch github && sudo chown root:root github && sudo chmod 600 github && sudo vi github"
	if !slices.ContainsFunc(of.Look, func(one document.Problem) bool { return strings.HasSuffix(one.What, typed) }) {
		t.Errorf("it has to end with %q, and says\n%v", typed, of.Look)
	}
}

// TestWhatIsNotReadForCertainGivesNothing, all of it is told at once, and no text of the file is: one may
// be a secret in a wrong place.
func TestWhatIsNotReadForCertainGivesNothing(t *testing.T) {
	const text = "ghp_madeup"
	for name, one := range map[string]struct {
		text string
		told []string
	}{
		"a type": {changed(t, "{id: standard}", "{id: standard, jobTimeout: !!str 1h}"), []string{"9 tiers[0].jobTimeout"}},
		"many things": {changed(t, "{id: standard}", "{id: standard, parallelism: 2, resources: {cpu: "+text+", memory: [1GiB], pids: "+text+"}, jobTimeout: "+text+"}\n  - {id: standard, jobTimeout: 0s}",
			"tokenFile: /run/secrets/runpool/github", "tokenFile: "+text+", token: "+text+", type: "+text,
			"https://github.com/example-company/app", "https://"+text+"@github.com/a", "[{tier: standard}]", "[{tier: other, scaleSetName: "+text+"}], cache: {enabled: "+text+"}") +
			"cache: {global: {maxManagedBytes: " + text + "}}\nnetwork: {profile: " + text + ", denyCIDRs: [" + text + ", ~]}\n",
			[]string{"5 targets[0].url", "5 targets[0].tiers[0].scaleSetName", "5 targets[0].cache.enabled", "7 credentials[0].tokenFile", "7 credentials[0].?", "7 credentials[0].type",
				"9 tiers[0].resources.cpu", "9 tiers[0].resources.memory", "9 tiers[0].resources.pids", "9 tiers[0].jobTimeout", "10 tiers[1].id", "10 tiers[1].jobTimeout",
				"11 cache.global.maxManagedBytes", "12 network.profile", "12 network.denyCIDRs[0]", "12 network.denyCIDRs[1]"}},
		"a shared machine that keeps nothing": {changed(t, "topology: dedicated-daemon", "topology: shared-daemon"), []string{"3 host"}},
		"a shared machine that says no disk":  {changed(t, "topology: dedicated-daemon", "topology: shared-daemon, reserve: {cpu: 1, memory: 1GiB}"), []string{"3 host.reserve"}},
		"what 1.x never took together": {changed(t, "targets:\n", "targets:\n  - {id: site, credential: github, tiers: [{tier: standard, scaleSetName: ci}, {tier: large, scaleSetName: ci}, {tier: other}]}\n",
			"{id: github,", "{id: github, clientID: a, tokenEnv: TOKEN,", "{id: standard}", "{id: standard}\n  - {id: large}\n  - {id: spare}\n  - {jobTimeout: 2h}",
			"tiers:\n", "  - {id: key, type: github_app, clientID: a, installationID: 1, privateKeyEnv: KEY, tokenFile: /a, filePermissions: ignore-mode-and-owner}\ntiers:\n"),
			[]string{"5 targets[0]", "5 targets[0].tiers[1]", "5 targets[0].tiers[2]", "8 credentials[0]", "8 credentials[0].clientID", "9 credentials[1].id", "9 credentials[1].tokenFile", "9 credentials[1].filePermissions", "13 tiers[2].id", "14 tiers[3]"}},
		"a credential of nobody":      {changed(t, "credential: github", "credential: other"), []string{"5 targets[0]", "7 credentials[0].id"}},
		"a credential with no secret": {changed(t, ", tokenFile: /run/secrets/runpool/github", ""), []string{"7 credentials[0]"}},
		"a file of version 2":         {changed(t, "com/v1", "com/v2", "kind: ", "isolation: "), []string{"1 apiVersion"}},
		"a file of a later version":   {changed(t, "com/v1", "com/v3"), []string{"1 apiVersion"}},
		"a file of nobody":            {changed(t, "apiVersion: runpool.rhobuild.com/v1\n", ""), []string{"1 apiVersion"}},
	} {
		of, err := Config("config.yaml", []byte(one.text), machine)
		problems, is := errors.AsType[document.Problems](err)
		var told []string
		for _, p := range problems {
			told = append(told, fmt.Sprintf("%d %s", p.Place.Line, p.Field))
		}
		if !is || !slices.Equal(told, one.told) || of.File != nil || strings.Contains(err.Error(), "madeup") {
			t.Errorf("%s: it gives %d bytes, and says\n%v", name, len(of.File), err)
		}
	}
}
