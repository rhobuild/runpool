// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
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
	aRange    = "it has to be a range of IPv4, as in 10.0.5.0/24, or 10.0.5.10/32 for one address"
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

// TestSixErrorsNameSixPlaces, in the order of the file, whichever of the two
// readers found each: whoever corrects a file does it once.
func TestSixErrorsNameSixPlaces(t *testing.T) {
	refuses(t, `isolation: none
reserve: {cpu: 1, memory: 2G, freeDisk: 20GiB}
profiles:
  - name: runpool-standard
    name: another
    cpu:
    memroy: 6GiB
targets:
  - {urls: [https://github.com/example-person/website], credential: github, profiles: [runpool-standard]}
credentials:
  - {name: github, githubTokenFile: /run/token}
`,
		"config.yaml:1:1: apiVersion: "+required,
		"config.yaml:2:27: reserve.memory: the unit of a size is B, KiB, MiB, GiB or TiB, since 1G is 1000M for some and 1024M for others",
		"config.yaml:4:5: profiles[0].memory: "+required,
		"config.yaml:5:5: profiles[0].name: it is here again, and the first is on line 4",
		"config.yaml:6:9: profiles[0].cpu: "+nothing,
		"config.yaml:7:5: profiles[0].?: "+ofProfile)
}

// TestWhatTheDocumentTellsIsToldOnce, though the field would refuse it as well, and
// it hides nothing that is beside it or inside it.
func TestWhatTheDocumentTellsIsToldOnce(t *testing.T) {
	refuses(t, with(t, "cpu: 1.5", "cpu: !x y"),
		"config.yaml:6:10: profiles[0].cpu: it begins with !, which gives a type: write the text alone, or put it in quotes")
	refuses(t, with(t, "cpu: 1.5", "cpu: 1.5\n    <<: {pids: 7}"),
		"config.yaml:7:5: profiles[0].?: it is a merge key: write the fields themselves")
	refuses(t, with(t, "{cpu: 1, memory: 2GiB, freeDisk: 20GiB}", "\n  !x cpu: 1\n  memory: 2GiB"),
		"config.yaml:4:3: reserve.cpu: it begins with !, which gives a type: write the text alone, or put it in quotes",
		"config.yaml:4:3: reserve.freeDisk: "+required)
	refuses(t, with(t, "{cpu: 1, memory: 2GiB, freeDisk: 20GiB}", "&a {cpu: 1, memory: 2GiB}"),
		"config.yaml:3:10: reserve: it begins with & or *, which name another value: write the value itself, or put the text in quotes",
		"config.yaml:3:10: reserve.freeDisk: "+required)
	refuses(t, with(t, "cpu: 1.5", "cpu: 1.5\n    cpu:"),
		"config.yaml:7:5: profiles[0].cpu: it is here again, and the first is on line 6")
	refuses(t, "a: 1\n  b: 2\n",
		"config.yaml:2:4: a colon does not go here: put a text that has one in quotes, or indent the line as those above")
}

// TestTheProblemsOfOneLineAreInItsOrder, and not in that of the table.
func TestTheProblemsOfOneLineAreInItsOrder(t *testing.T) {
	refuses(t, with(t, "{cpu: 1, memory: 2GiB, freeDisk: 20GiB}", "{freeDisk: 20GiB, memory: , cpu: }"),
		"config.yaml:3:36: reserve.memory: "+nothing, "config.yaml:3:43: reserve.cpu: "+nothing)
}

// TestAnotherVersionIsToldAlone, since each of its fields would be a problem here.
// One that says nothing, or that shows this version and has a character that nobody
// sees, is told as any other field.
func TestAnotherVersionIsToldAlone(t *testing.T) {
	refuses(t, "apiVersion: runpool.rhobuild.com/v1\nkind: RunpoolConfig\ntiers: []\n",
		"config.yaml:1:13: apiVersion: it has to be runpool.rhobuild.com/v2")
	refuses(t, with(t, "/v2\nisolation: none", "/v2\u200b\nisolation:"),
		"config.yaml:1:13: apiVersion: a line break, a tab, a space of another kind or a character that nobody sees stands in it",
		"config.yaml:2:11: isolation: "+nothing)
	refuses(t, with(t, "runpool.rhobuild.com/v2\nisolation: none", "''\nisolation:"),
		"config.yaml:1:13: apiVersion: "+nothing, "config.yaml:2:11: isolation: "+nothing)
}

// TestAZeroIsAZero, and where none means anything it is refused.
func TestAZeroIsAZero(t *testing.T) {
	f := parsed(t, with(t, "{cpu: 1, memory: 2GiB, freeDisk: 20GiB}", "{cpu: 0, memory: 0B, freeDisk: 0B}")+
		"cacheVolumes: {unusedFor: 0h}\nhistory: {maxAge: 0h}\n")
	if f.Reserve != (Reserve{}) || f.CacheVolumes.UnusedFor != 0 || f.History.MaxAge != 0 {
		t.Errorf("zeros are read as %+v, %+v and %+v", f.Reserve, f.CacheVolumes, f.History)
	}
	for file, want := range map[string]string{
		with(t, "cpu: 1.5", "cpu: 1.5\n    jobTimeout: 0h"):                  "7:17: profiles[0].jobTimeout: ",
		smallest + "cacheVolumes: {maxSize: 0B}\n":                           "15:25: cacheVolumes.maxSize: ",
		smallest + "cacheVolumes: {maxSizePerRepository: 0B}\n":              "15:38: cacheVolumes.maxSizePerRepository: ",
		strings.Replace(whole, "installationID: 10", "installationID: 0", 1): "17:63: credentials[0].githubApp.installationID: ",
	} {
		refuses(t, file, "config.yaml:"+want+overZero)
	}
}

// TestNothingWrittenIsRefused, since nobody can tell a field that was forgotten
// from one that was left empty. A list that may be absent may be empty too, and
// so may the value of a variable.
func TestNothingWrittenIsRefused(t *testing.T) {
	for file, want := range map[string]string{
		with(t, "cpu: 1.5", "cpu:"):                                           "6:9: profiles[0].cpu: " + nothing,
		with(t, "cpu: 1.5", "cpu: null"):                                      "6:10: profiles[0].cpu: " + nothing,
		with(t, "credential: github", `credential: ""`):                       "10:17: targets[0].credential: " + nothing,
		smallest + "log:\n":                                                   "15:5: log: " + nothing,
		smallest + "everyProfile: {labels: [a, ~]}\n":                         "15:28: everyProfile.labels[1]: " + nothing,
		smallest + "everyProfile: {labels: ['']}\n":                           "15:25: everyProfile.labels[0]: " + nothing,
		smallest + "everyProfile: {env: {A: }}\n":                             "15:25: everyProfile.env.?: " + nothing,
		smallest + "everyProfile: {files: {/opt/a: ''}}\n":                    "15:32: everyProfile.files.?: " + nothing,
		with(t, "[runpool-standard]", "[]"):                                   "11:15: targets[0].profiles: " + noneInIt,
		with(t, "[https://github.com/example-person/website]", "[]"):          "9:11: targets[0].urls: " + noneInIt,
		with(t, "\n  - name: github\n    githubTokenFile: /run/token", " []"): "12:14: credentials: " + noneInIt,
	} {
		refuses(t, file, "config.yaml:"+want)
	}
	parsed(t, smallest+"log: {}\nnetwork: {denyCIDRs: []}\neveryProfile: {labels: [], env: {A: ''}, files: {}}\n")
}

// TestEachFieldHasItsForm: what stands there is told by the form that it needs.
func TestEachFieldHasItsForm(t *testing.T) {
	for file, want := range map[string]string{
		with(t, "isolation: none", "isolation: userns"):                          "2:12: isolation: it has to be none",
		with(t, "cpu: 1.5", "cpu: [1.5]"):                                        "6:10: profiles[0].cpu: " + oneText,
		with(t, "[https://github.com/example-person/website]", "https://a.b/c"):  "9:11: targets[0].urls: " + aList,
		with(t, "[https://github.com/example-person/website]", "[http://a.b/c]"): "9:12: targets[0].urls[0]: its scheme has to be https",
		with(t, "[runpool-standard]", "{runpool-standard: 1}"):                   "11:15: targets[0].profiles: " + aList,
		smallest + "log: debug\n":                                                "15:6: log: " + aMapping,
		smallest + "log: {level: INFO}\n":                                        "15:14: log.level: it has to be debug or info or warn or error",
		smallest + "everyProfile: {env: [A]}\n":                                  "15:21: everyProfile.env: " + aMapping,
		smallest + "everyProfile: {env: {A: [b]}}\n":                             "15:25: everyProfile.env.?: " + oneText,
		smallest + "network: {denyCIDRs: [10.0.5.10]}\n":                         "15:23: network.denyCIDRs[0]: " + aRange,
		smallest + "network: {denyCIDRs: ['fd00::/8']}\n":                        "15:23: network.denyCIDRs[0]: fd00::/8 is no range of IPv4, and a job has no other",
		smallest + "network: {denyCIDRs: [10.0.5.10/24]}\n":                      "15:23: network.denyCIDRs[0]: 10.0.5.10/24 does not begin with its first address, which is 10.0.5.0/24",
		smallest + "network: {denyCIDRs: [0.0.0.0/0]}\n":                         "15:23: network.denyCIDRs[0]: 0.0.0.0/0 is every address, and a range names some of them",
	} {
		refuses(t, file, "config.yaml:"+want)
	}
}

// TestAFieldIsRequiredWhereItsMappingIs, and a form that a credential does not
// have asks for nothing.
func TestAFieldIsRequiredWhereItsMappingIs(t *testing.T) {
	refuses(t, with(t, "githubTokenFile: /run/token", "githubApp: {clientID: client, installationID: 1}"),
		"config.yaml:14:16: credentials[0].githubApp.privateKeyFile: "+required)
	refuses(t, "apiVersion: runpool.rhobuild.com/v2\n",
		"config.yaml:1:1: isolation: "+required, "config.yaml:1:1: reserve: "+required, "config.yaml:1:1: profiles: "+required,
		"config.yaml:1:1: targets: "+required, "config.yaml:1:1: credentials: "+required)
}

// TestEachRequiredFieldIsAskedFor: the smallest file has none to spare, and neither
// have the two forms of a credential that have more than one field.
func TestEachRequiredFieldIsAskedFor(t *testing.T) {
	file := edited(t, smallest, "cpu: 1.5", "cpu: 1.5\n    image: example/ci:9\n    imageCredential: images",
		"githubTokenFile: /run/token", "githubApp: {clientID: a, installationID: 1, privateKeyFile: /b}\n"+
			"  - name: images\n    registry: {username: a, passwordFile: /c}")
	spare := []string{"githubApp", "registry", "image", "imageCredential"}
	parsed(t, file)
	top, err := document.Read("config.yaml", []byte(file), names(new(File).fields()))
	if err != nil {
		t.Fatal(err)
	}
	var walk func(v document.Value)
	walk = func(v document.Value) {
		if v.Key != v.Place && !slices.Contains(spare, v.Name()) {
			_, err := Parse("config.yaml", []byte(instead(file, v.Key, v.Name(), "another")), machine)
			if !strings.Contains(fmt.Sprint(err), v.Field+": "+required) {
				t.Errorf("without %s it is told as\n%v", v.Field, err)
			}
		}
		for _, inside := range v.Inside() {
			walk(inside)
		}
	}
	walk(top)
}

// instead is a file with another text in one place.
func instead(file string, place document.Place, old, other string) string {
	lines := strings.Split(file, "\n")
	line, at := lines[place.Line-1], place.Column-1
	lines[place.Line-1] = line[:at] + other + line[at+len(old):]
	return strings.Join(lines, "\n")
}

// TestNoProblemRepeatsTheFile: a token may stand in any place of it, and what is
// said is the same with another one there. The two have no character in the same
// place, so a single one would be seen.
func TestNoProblemRepeatsTheFile(t *testing.T) {
	top, err := document.Read("config.yaml", []byte(whole), nil)
	if err != nil {
		t.Fatal(err)
	}
	refused := 0
	judge := func(place document.Place, text string) {
		said := func(secret string) string {
			_, err := Parse("config.yaml", []byte(instead(whole, place, text, secret)), machine)
			return fmt.Sprint(err)
		}
		one, other := said("ghp7Qz"), said("z_oB19")
		if one != other {
			t.Errorf("at %s it is told as\n%s\nand with another secret as\n%s", place, one, other)
		}
		if one != "<nil>" {
			refused++
		}
	}
	var walk func(v document.Value)
	walk = func(v document.Value) {
		if v.Key != v.Place {
			judge(v.Key, v.Name())
		}
		if v.Kind() == document.Text && v.Text() != "" {
			judge(v.Place, v.Text())
		}
		for _, inside := range v.Inside() {
			walk(inside)
		}
	}
	walk(top)
	if refused < 80 { // some of the texts may be anything, and are read
		t.Errorf("%d places refuse a secret; want most of them", refused)
	}
}

// FuzzParse: a problem is at a place that the file has, since a person goes there,
// and one file is always the same configuration or the same refusal.
func FuzzParse(f *testing.F) {
	for _, seed := range []string{whole, smallest, two, "", "apiVersion:", "profiles: [{env: {? [a] : b}}]\n", "targets:\n- urls: [&a x, *a]\n"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, file []byte) {
		read, err := Parse("config.yaml", file, machine)
		again, other := Parse("config.yaml", file, machine)
		if !reflect.DeepEqual(read, again) || !reflect.DeepEqual(err, other) {
			t.Errorf("it is read as\n%+v, %v\nand then as\n%+v, %v", read, err, again, other)
		}
		var problems document.Problems
		if (read == nil) != errors.As(err, &problems) || (read == nil) != (len(problems) > 0) {
			t.Fatalf("it is read as %+v with the error %v", read, err)
		}
		lines := bytes.Split(file, []byte("\n"))
		for _, p := range problems {
			line, column := p.Place.Line, p.Place.Column
			if line == 0 && column == 0 && p.Field == "" { // of the whole file
				continue
			}
			if line < 1 || line > len(lines) || column < 1 || column > len(lines[line-1])+1 {
				t.Errorf("%q, of %q, is told at %d:%d", p.What, p.Field, line, column)
			}
		}
	})
}
