// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/config/document"
)

const (
	nothing   = "nothing is written in it"
	noneInIt  = "it is empty, and it needs one at least"
	overZero  = "it has to be more than zero"
	required  = "it is required, and it is not here"
	oneText   = "it has to be one text"
	aList     = "it has to be a list, as in [one, another], or with a line that begins with - for each"
	aMapping  = "it has to be a mapping, with a line under it for each name"
	ofProfile = "there is no such field here, and there are name, cpu, memory, swap, pids, jobTimeout, image, imageCredential, " +
		"labels, env, files, allowPrivateCIDRs"
)

// edited is a file with other texts in the place of some of its own, which come in
// pairs.
func edited(t *testing.T, file string, pairs ...string) string {
	t.Helper()
	for i := 0; i < len(pairs); i += 2 {
		if strings.Count(file, pairs[i]) != 1 {
			t.Fatalf("%q is not once in the file\n%s", pairs[i], file)
		}
		file = strings.Replace(file, pairs[i], pairs[i+1], 1)
	}
	return file
}

// with is the smallest file with another text in the place of one of its own.
func with(t *testing.T, old, other string) string {
	t.Helper()
	return edited(t, smallest, old, other)
}

// refuses asks for the whole text of a refusal, so nothing of the file is in it
// that the test does not have.
func refuses(t *testing.T, file string, want ...string) {
	t.Helper()
	f, err := Parse("config.yaml", []byte(file), machine)
	var problems document.Problems
	if f != nil || !errors.As(err, &problems) {
		t.Fatalf("it is read as %+v, with the error %v; want it refused with %q", f, err, want)
	}
	if got := err.Error(); got != strings.Join(want, "\n") {
		t.Errorf("it is refused with\n%s\nand has to be with\n%s", got, strings.Join(want, "\n"))
	}
}

// TestAnotherVersionIsToldAlone, since each of its fields would be a problem here.
// One that says nothing, or that has a character that nobody sees, is told as any
// other field.
func TestAnotherVersionIsToldAlone(t *testing.T) {
	refuses(t, "apiVersion: runpool.rhobuild.com/v1\nkind: RunpoolConfig\ntiers: []\n",
		"config.yaml:1:13: apiVersion: it has to be runpool.rhobuild.com/v2")
	refuses(t, with(t, "/v2\nisolation: none", "/v2\u200b\nisolation:"),
		"config.yaml:1:13: apiVersion: a line break, a tab, a space of another kind or a character that nobody sees stands in it",
		"config.yaml:2:11: isolation: "+nothing)
	refuses(t, with(t, "runpool.rhobuild.com/v2\nisolation: none", "''\nisolation:"),
		"config.yaml:1:13: apiVersion: "+nothing, "config.yaml:2:11: isolation: "+nothing)
}

// TestARequiredFieldIsAskedFor, and none of a form that a credential does not have.
func TestARequiredFieldIsAskedFor(t *testing.T) {
	refuses(t, "apiVersion: runpool.rhobuild.com/v2\n",
		"config.yaml:1:1: isolation: "+required, "config.yaml:1:1: reserve: "+required, "config.yaml:1:1: profiles: "+required,
		"config.yaml:1:1: targets: "+required, "config.yaml:1:1: credentials: "+required)
	var want []string
	for _, field := range []string{
		"3:10: reserve.cpu", "3:10: reserve.memory", "3:10: reserve.freeDisk",
		"4:12: profiles[0].name", "4:12: profiles[0].cpu", "4:12: profiles[0].memory",
		"5:11: targets[0].urls", "5:11: targets[0].credential", "5:11: targets[0].profiles",
		"7:5: credentials[0].name", "7:16: credentials[0].githubApp.clientID", "7:16: credentials[0].githubApp.installationID", "7:16: credentials[0].githubApp.privateKeyFile",
		"8:5: credentials[1].name", "8:15: credentials[1].registry.username", "8:15: credentials[1].registry.passwordFile",
	} {
		want = append(want, "config.yaml:"+field+": "+required)
	}
	refuses(t, "apiVersion: runpool.rhobuild.com/v2\nisolation: none\nreserve: {}\nprofiles: [{}]\ntargets: [{}]\n"+
		"credentials:\n  - githubApp: {}\n  - registry: {}\n", want...)
}

// TestNothingWrittenIsRefused, since nobody can tell a field that was forgotten from one
// that was left empty. A list that may be absent may be empty too, and so may the value of
// a variable. A zero is a zero.
func TestNothingWrittenIsRefused(t *testing.T) {
	refusals(t, map[string]judged{
		"no value":             {with(t, "cpu: 1.5", "cpu:»"), "profiles[0].cpu: " + nothing},
		"an empty text":        {with(t, "credential: github", `credential: »""`), "targets[0].credential: " + nothing},
		"one of a list":        {smallest + "everyProfile: {labels: [a, »~]}\n", "everyProfile.labels[1]: " + nothing},
		"a variable":           {smallest + "everyProfile: {env: {A: »}}\n", "everyProfile.env.?: " + nothing},
		"a file":               {smallest + "everyProfile: {files: {/opt/a: »''}}\n", "everyProfile.files.?: " + nothing},
		"no profile":           {with(t, "[runpool-standard]", "»[]"), "targets[0].profiles: " + noneInIt},
		"a list of no mapping": {with(t, "\n  - name: github\n    githubTokenFile: /run/token", " »[]"), "credentials: " + noneInIt},
	})
	f := parsed(t, with(t, "{cpu: 1, memory: 2GiB, freeDisk: 20GiB}", "{cpu: 0, memory: 0B, freeDisk: 0B}")+
		"cacheVolumes: {unusedFor: 0h}\nhistory: {maxAge: 0h}\nlog: {}\nnetwork: {denyCIDRs: []}\neveryProfile: {labels: [], env: {A: ''}, files: {}}\n")
	if f.Reserve != (Reserve{}) || f.CacheVolumes.UnusedFor != 0 || f.History.MaxAge != 0 {
		t.Errorf("zeros are read as %+v, %+v and %+v", f.Reserve, f.CacheVolumes, f.History)
	}
}

// TestEachFieldHasItsForm: what stands there is told by the form that it needs.
func TestEachFieldHasItsForm(t *testing.T) {
	refusals(t, map[string]judged{
		"one of some words":   {with(t, "isolation: none", "isolation: »userns"), "isolation: it has to be none"},
		"a list for a text":   {with(t, "cpu: 1.5", "cpu: »[1.5]"), "profiles[0].cpu: " + oneText},
		"a text for a list":   {with(t, "[https://github.com/example-person/website]", "»https://a.b/c"), "targets[0].urls: " + aList},
		"a text for a block":  {smallest + "log: »debug\n", "log: " + aMapping},
		"a list for the keys": {smallest + "everyProfile: {env: »[A]}\n", "everyProfile.env: " + aMapping},
		"an address": {
			smallest + "network: {denyCIDRs: [»10.0.5.10]}\n",
			"network.denyCIDRs[0]: it has to be a range of IPv4, as in 10.0.5.0/24, or 10.0.5.10/32 for one address",
		},
		"a range that egress refuses": {
			smallest + "network: {denyCIDRs: [»10.0.5.10/24]}\n",
			"network.denyCIDRs[0]: 10.0.5.10/24 does not begin with its first address, which is 10.0.5.0/24",
		},
	})
}

// TestNoProblemRepeatsTheFile: a token may stand in any place of it.
func TestNoProblemRepeatsTheFile(t *testing.T) {
	const token = "ghp7Qz"
	top, err := document.Read("config.yaml", []byte(whole), nil)
	if err != nil {
		t.Fatal(err)
	}
	refused, lines := 0, strings.SplitAfter(whole, "\n")
	puts := func(place document.Place, old string) {
		line, at := lines[place.Line-1], place.Column-1
		file := strings.Join(lines[:place.Line-1], "") + line[:at] + token + line[at+len(old):] + strings.Join(lines[place.Line:], "")
		if _, err := Parse("config.yaml", []byte(file), machine); err != nil {
			refused++
			if strings.Contains(err.Error(), token) {
				t.Errorf("at %s it is told as\n%v", place, err)
			}
		}
	}
	var walk func(v document.Value)
	walk = func(v document.Value) {
		if v.Key != v.Place {
			puts(v.Key, v.Name())
		}
		if v.Kind() == document.Text && v.Text() != "" {
			puts(v.Place, v.Text())
		}
		for _, inside := range v.Inside() {
			walk(inside)
		}
	}
	walk(top)
	if refused < 80 { // some of the texts may be anything, and are read
		t.Errorf("%d places refuse a token; want most of them", refused)
	}
}
