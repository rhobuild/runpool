// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"fmt"
	"strings"
	"testing"
)

// two has two profiles, each asked for from another place, and one line for each.
const two = `apiVersion: runpool.rhobuild.com/v2
isolation: none
reserve: {cpu: 1, memory: 2GiB, freeDisk: 20GiB}
profiles:
  - {name: small, cpu: 1, memory: 2GiB}
  - {name: large, cpu: 2, memory: 4GiB}
targets:
  - {urls: [https://github.com/example-person/app], credential: person, profiles: [small]}
  - {urls: [https://github.com/example-company], runnerGroup: Deploy, credential: company, profiles: [large]}
credentials:
  - {name: person, githubTokenFile: /run/person}
  - {name: company, githubTokenFile: /run/company}
`

// changed is that file with other texts in the place of some of its own, in pairs.
func changed(t *testing.T, pairs ...string) string {
	t.Helper()
	return edited(t, two, pairs...)
}

// judged is a file with the mark » before each value of which something is told, and
// what is told, in its order: the field and the whole text, which has nothing of the
// file that the test does not have.
type judged struct{ file, told string }

// places takes the marks out of a file, and puts the place of each before what is
// told of it.
func (one judged) places() (file, told string) {
	file = one.file
	for _, line := range strings.Split(one.told, "\n") {
		before, after, _ := strings.Cut(file, "»")
		file = before + after
		told += fmt.Sprintf("config.yaml:%d:%d: %s\n", strings.Count(before, "\n")+1, len(before)-strings.LastIndex(before, "\n"), line)
	}
	return file, strings.TrimSuffix(told, "\n")
}

// refusals holds each case to all that it is refused with, and to nothing else.
func refusals(t *testing.T, cases map[string]judged) {
	t.Helper()
	for name, one := range cases {
		t.Run(name, func(t *testing.T) {
			file, told := one.places()
			refuses(t, file, strings.Split(told, "\n")...)
		})
	}
}

// accepted holds a file to what is told of it as a warning, or to nothing.
func accepted(t *testing.T, one judged) {
	t.Helper()
	file, want := one.file, ""
	if one.told != "" {
		file, want = one.places()
	}
	got := ""
	if warnings := parsed(t, file).Warnings; len(warnings) > 0 {
		got = warnings.Error()
	}
	if got != want {
		t.Errorf("it is read with\n%s\nand has to be with\n%s", got, want)
	}
}

// TestAllThatIsWrongComesAtOnce, in the order of the file: what is not YAML of ours, what a
// field has by itself, and what one says against another.
func TestAllThatIsWrongComesAtOnce(t *testing.T) {
	refusals(t, map[string]judged{"all": {
		changed(t, "apiVersion: runpool.rhobuild.com/v2\n", "»", "{name: small, cpu: 1, memory: 2GiB}", "»{name: small, labels: [»large], cpu: », »name: a}",
			"credential: person", "credential: »persons", "name: person", "name: »person") + "cacheVolumes: {maxSize: »14GiB}\nlog: {level: »loud, »form: text}\n",
		"apiVersion: " + required + "\n" +
			"profiles[0].memory: " + required + "\n" +
			"profiles[0].labels[0]: line 5 has it as the name of a profile, which gets that one and no other\n" +
			"profiles[0].cpu: " + nothing + "\n" +
			"profiles[0].name: it is here again, and the first is on line 4\n" +
			"targets[0].credential: no credential has this name\n" +
			"credentials[0].name: nothing uses this credential\n" +
			"cacheVolumes.maxSize: it is under maxSizePerRepository, which is 15GiB when the file does not say it\n" +
			"log.level: it has to be debug or info or warn or error\n" +
			"log.?: there is no such field here, and there are level, format",
	}})
}

// TestWhatIsNotReadIsToldOnce: a value that is refused, or a field whose name is
// written wrong, is what has to be corrected, and not all that would follow from it.
func TestWhatIsNotReadIsToldOnce(t *testing.T) {
	const registry = "  - {name: images, registry: {username: bot, passwordFile: /run/password}}\n"
	const typed = "it begins with !, which gives a type: write the text alone, or put it in quotes"
	refusals(t, map[string]judged{
		"an image": {
			changed(t, "memory: 2GiB}", "memory: 2GiB, image: »!x ci:1, imageCredential: images}") + registry, "profiles[0].image: " + typed,
		},
		"the name of an image": {
			changed(t, "memory: 2GiB}", "memory: 2GiB, »imagee: ci:1, imageCredential: images}") + registry, "profiles[0].?: " + ofProfile,
		},
		"a credential of an image": {
			changed(t, "memory: 2GiB}", "memory: 2GiB, image: ci:1, imageCredential: »'images '}") + registry, "profiles[0].imageCredential: it begins or ends with a space",
		},
		"the first key of a mapping": {
			changed(t, "{cpu: 1, memory: 2GiB, freeDisk: 20GiB}", "\n  »»!x cpu: 1\n  memory: 2GiB"), "reserve.cpu: " + typed + "\nreserve.freeDisk: " + required,
		},
		"a merge key": {changed(t, "name: small", "name: small, »<<: {pids: 7}"), "profiles[0].?: it is a merge key: write the fields themselves"},
		"the whole file": {
			"a: 1\n  b»: 2\n", "a colon does not go here: put a text that has one in quotes, or indent the line as those above",
		},
		"the entries that ask": {
			edited(t, two, "  - {urls: [https://github.com/example-person/app], credential: person, profiles: [small]}\n", "",
				"  - {urls: [https://github.com/example-company], runnerGroup: Deploy, credential: company, profiles: [large]}\n", "", "targets:\n", "targets: »[]\n"),
			"targets: " + noneInIt,
		},
		"the name of a size": {
			two + "cacheVolumes: {maxSize: 5GiB, »maxSizePerRepositry: 4GiB}\n",
			"cacheVolumes.?: there is no such field here, and there are maxSize, maxSizePerRepository, unusedFor",
		},
		"a size": {two + "cacheVolumes: {maxSize: », maxSizePerRepository: 11GiB}\n", "cacheVolumes.maxSize: " + nothing},
		"a name of a profile": {
			changed(t, "name: small", "name: »'small one'"), "profiles[0].name: it has a character that is no letter from a to z, no digit and none of '.', '_' and '-'",
		},
		"a name that a target asks for": {
			changed(t, "profiles: [small]", "profiles: [small, »[large]]", "profiles: [large]", "profiles: [small]"), "targets[0].profiles[1]: " + oneText,
		},
		"an address":     {changed(t, "https://github.com/example-company", "»http://github.com/example-company"), "targets[1].urls[0]: its scheme has to be https"},
		"a runner group": {changed(t, "runnerGroup: Deploy", "runnerGroup: »[Deploy]"), "targets[1].runnerGroup: " + oneText},
		"the name of a runner group": {
			changed(t, "runnerGroup: Deploy", "»runnergroup: Deploy"),
			"targets[1].?: there is no such field here, and there are urls, runnerGroup, credential, profiles, cacheVolume, unsafePublicRepositories",
		},
		"the name of a form": {
			changed(t, "githubTokenFile: /run/person", "»tokenFile: /run/person"),
			"credentials[0].?: there is no such field here, and there are name, githubTokenFile, githubApp, registry, unsafeFilePermissions",
		},
		"every profile": {
			edited(t, two+registry, "  - {name: small, cpu: 1, memory: 2GiB}\n", "", "  - {name: large, cpu: 2, memory: 4GiB}\n", "", "profiles:\ntargets", "profiles: »small\ntargets"),
			"profiles: " + aList,
		},
	})
}
