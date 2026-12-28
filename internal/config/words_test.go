// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/labels"
)

// TestAWordIsTrueAndOfOneProfile: each word that would break it, and where it stands.
func TestAWordIsTrueAndOfOneProfile(t *testing.T) {
	const (
		ofOthers = "other runners have this word too, so it gets no profile alone: it may be a label"
		ofName   = "line 5 has it as the name of a profile, which gets that one and no other"
		untrue   = "it is not true of this machine, which has linux and x64"
		hosted   = "GitHub has this label for machines of its own, which serve the address on line %d too and get the jobs that ask for it alone: use another word"
		twice    = "line 5 has this name too, and a name gets one profile"
		tooMany  = "a profile has at most 20 words, with its name and those of everyProfile, and this is one more"
	)
	small := func(name string) string { return changed(t, "name: small", "name: »"+name, "[small]", "["+name+"]") }
	large := func(labels string) string { return changed(t, "name: large", "name: large, labels: ["+labels+"]") }
	every := func(labels string) string { return two + "everyProfile: {labels: [" + labels + "]}\n" }
	words := func(n int) string {
		var all []string
		for i := range n {
			all = append(all, fmt.Sprintf("word%d", i))
		}
		return strings.Join(all, ", ")
	}
	refusals(t, map[string]judged{
		"a label with a space": {
			large("»team a"), "profiles[1].labels[0]: it has a character that is no letter from a to z, no digit and none of '.', '_' and '-'",
		},
		"a label that is too long": {large("»" + strings.Repeat("a", labels.MaxLength+1)), "profiles[1].labels[0]: it has more than 64 characters"},
		"a name that is too long": {
			small(strings.Repeat("a", labels.MaxProfile+1)),
			fmt.Sprintf("profiles[0].name: it has more than %d characters, so the name of its scale set may be too long for GitHub: shorten it", labels.MaxProfile),
		},
		"a name twice, with other capitals": {
			changed(t, "name: large", "name: »Small", "[large]", "[Small]"), "profiles[1].name: " + twice,
		},
		"a name that is a label of another": {large("»SMALL"), "profiles[1].labels[0]: " + ofName},
		"a name that is a label of its own": {
			changed(t, "name: small", "name: small, labels: [»small]"), "profiles[0].labels[0]: " + ofName,
		},
		"a name that is a label of all": {every("»small"), "everyProfile.labels[0]: " + ofName},
		"a label twice in a profile":    {large("java, »Java"), "profiles[1].labels[1]: line 6 has it already"},
		"a label twice in all":          {every("java, »Java"), "everyProfile.labels[1]: line 13 has it already"},
		"a label of all in a profile":   {large("»java") + "everyProfile: {labels: [Java]}\n", "profiles[1].labels[0]: line 13 has it already"},
		"a name three times, and of others too": {
			changed(t, "name: small", "name: »linux", "name: large, cpu: 2, memory: 4GiB}", "name: »»linux, cpu: 2, memory: 4GiB}\n  - {name: »»Linux, cpu: 2, memory: 4GiB}", "[small]", "[linux]", "[large]", "[Linux]"),
			"profiles[0].name: " + ofOthers + "\nprofiles[1].name: " + twice + "\nprofiles[1].name: " + ofOthers + "\nprofiles[2].name: " + twice + "\nprofiles[2].name: " + ofOthers,
		},
		"a label three times in all": {
			two + "everyProfile:\n  labels:\n    - java\n    - »Java\n    - »JAVA\n",
			"everyProfile.labels[1]: line 15 has it already\neveryProfile.labels[2]: line 15 has it already",
		},
		"a label of GitHub in a profile that two entries offer": {
			changed(t, "name: small", "name: small, labels: [»ubuntu-latest]", "[large]", "[large, small]"), "profiles[0].labels[0]: " + fmt.Sprintf(hosted, 8),
		},
		"a label of GitHub in a profile that is asked for with other capitals": {
			changed(t, "name: large", "name: large, labels: [»ubuntu-latest]", "[large]", "[»Large]"),
			"profiles[1].labels[0]: " + fmt.Sprintf(hosted, 9) + "\ntargets[1].profiles[0]: line 6 has this name with other capitals: write it as it is there",
		},
		"self-hosted as a name":            {small("Self-Hosted"), "profiles[0].name: " + ofOthers},
		"the system as a name":             {small("linux"), "profiles[0].name: " + ofOthers},
		"the architecture as a name":       {small("X64"), "profiles[0].name: " + ofOthers},
		"another system as a name":         {small("windows"), "profiles[0].name: " + untrue},
		"another architecture as a label":  {large("»arm64"), "profiles[1].labels[0]: " + untrue},
		"another system as a label of all": {every("»macOS"), "everyProfile.labels[0]: " + untrue},
		"a label of GitHub as a name":      {small("ubuntu-latest"), "profiles[0].name: " + fmt.Sprintf(hosted, 8)},
		"a label of GitHub":                {large("»ubuntu-latest"), "profiles[1].labels[0]: " + fmt.Sprintf(hosted, 9)},
		"a label of GitHub for all":        {every("»Ubuntu-Latest"), "everyProfile.labels[0]: " + fmt.Sprintf(hosted, 8)},
		"a label of GitHub at another of its hosts": {
			edited(t, large("»ubuntu-latest"), "https://github.com/example-company", "https://example.ghe.com/example-company"),
			"profiles[1].labels[0]: " + fmt.Sprintf(hosted, 9),
		},
		"a word over the most in a profile": {
			large(words(17)+", »java, large-disk") + "everyProfile: {labels: [office, linux]}\n", "profiles[1].labels[17]: " + tooMany,
		},
		"a word over the most in all, once": {every(words(19) + ", »java"), "everyProfile.labels[19]: " + tooMany},
	})
	for name, file := range map[string]string{
		"the most words are read":   large(words(18)) + "everyProfile: {labels: [linux]}\n",
		"the longest label is read": large(strings.Repeat("a", labels.MaxLength)),
		"the longest name is read":  edited(t, small(strings.Repeat("a", labels.MaxProfile)), "»", ""),
	} {
		t.Run(name, func(t *testing.T) { accepted(t, judged{file: file}) })
	}
}

// TestTheMachineSaysWhichWordIsTrue, in each spelling of its architecture.
func TestTheMachineSaysWhichWordIsTrue(t *testing.T) {
	for _, tc := range []struct{ machine, holds, not, told string }{
		{"amd64", "x64", "arm64", "x64"}, {"x86_64", "amd64", "aarch64", "x64"}, {"arm64", "ARM64", "X64", "arm64"}, {"riscv64", "RISCV64", "x64", "riscv64"},
	} {
		file := func(label string) []byte {
			return []byte(changed(t, "name: small", "name: small, labels: ["+label+"]"))
		}
		if _, err := Parse("config.yaml", file(tc.holds), tc.machine); err != nil {
			t.Errorf("on %s, %s is told as %v", tc.machine, tc.holds, err)
		}
		want := "config.yaml:5:28: profiles[0].labels[0]: it is not true of this machine, which has linux and " + tc.told
		if _, err := Parse("config.yaml", file(tc.not), tc.machine); fmt.Sprint(err) != want {
			t.Errorf("on %s, %s is told as %v; want %s", tc.machine, tc.not, err, want)
		}
	}
}

// TestWhatIsAcceptedWithAWarning, and what is accepted with none.
func TestWhatIsAcceptedWithAWarning(t *testing.T) {
	const (
		ofAll   = "a job that was written for other machines may come here, since every runner of one's own has this word"
		someDay = "it begins as the labels of GitHub's own machines, which serve the address on line 9 too: it may be one of them some day"
	)
	server := func(file string) string {
		return edited(t, file, "https://github.com/example-company", "https://github.example.com/example-company")
	}
	large := func(labels string) string { return changed(t, "name: large", "name: large, labels: ["+labels+"]") }
	for name, one := range map[string]judged{
		"nothing to tell":               {file: two},
		"self-hosted as a label":        {large("»self-hosted"), "profiles[1].labels[0]: " + ofAll},
		"self-hosted as a label of all": {two + "everyProfile: {labels: [»Self-Hosted]}\n", "everyProfile.labels[0]: " + ofAll},
		"self-hosted at a server":       {server(large("»self-hosted")), "profiles[1].labels[0]: " + ofAll},
		"a word that GitHub may take":   {large("»ubuntu-gpu"), "profiles[1].labels[0]: " + someDay},
		"a name that GitHub may take":   {changed(t, "name: large", "name: »macos-large-disk", "[large]", "[macos-large-disk]"), "profiles[1].name: " + someDay},
		"two, of a profile and then of all": {
			large("»ubuntu-gpu") + "everyProfile: {labels: [»self-hosted]}\n", "profiles[1].labels[0]: " + someDay + "\neveryProfile.labels[0]: " + ofAll,
		},
		"two of one line":                    {large("»windows-tools, »self-hosted"), "profiles[1].labels[0]: " + someDay + "\nprofiles[1].labels[1]: " + ofAll},
		"a word of GitHub at a server":       {file: server(large("ubuntu-latest"))},
		"a word like GitHub's at a server":   {file: server(large("ubuntu-gpu"))},
		"a name of GitHub at a server alone": {file: server(changed(t, "name: large", "name: ubuntu-latest", "[large]", "[ubuntu-latest]"))},
	} {
		t.Run(name, func(t *testing.T) { accepted(t, one) })
	}
}

// TestANameNeverGetsTwo: of 10,000 sets of profiles that are accepted, no name of a
// profile is held by another one. They are drawn from few words, so that many meet.
func TestANameNeverGetsTwo(t *testing.T) {
	pool := []string{"small", "Small", "large", "LARGE", "java", "Java", "team-a", "Team-A", "office", "disk", "gpu",
		"db", "deploy", "standard", "linux", "x64"}
	draw := rand.New(rand.NewPCG(1, 2))
	some := func(most int) (words []word) {
		for range draw.IntN(most + 1) {
			words = append(words, word{text: pool[draw.IntN(len(pool))]})
		}
		return words
	}
	texts := func(words []word) (texts []string) {
		for _, one := range words {
			texts = append(texts, one.text)
		}
		return texts
	}
	drawn, refused := 0, 0
	for drawn < 10_000 {
		every, profiles := wording{labels: some(1)}, make([]wording, 2+draw.IntN(2))
		for i := range profiles {
			profiles[i] = wording{name: word{text: pool[draw.IntN(len(pool))]}, labels: some(2)}
		}
		if len(judgeWords(machine, every, profiles).wrong) > 0 {
			refused++
			continue
		}
		drawn++
		var sets []labels.Set
		for _, p := range profiles {
			sets = append(sets, labels.Set{
				Name: p.name.text, Profile: p.name.text, Architecture: machine,
				Labels: slices.Concat([]string{p.name.text}, texts(every.labels), texts(p.labels)),
			})
		}
		for _, p := range profiles {
			if who := labels.Who([]string{p.name.text}, sets); len(who) != 1 || who[0].Profile != p.name.text {
				t.Fatalf("%q gets %+v of %+v", p.name.text, who, sets)
			}
		}
	}
	if refused < drawn {
		t.Errorf("%d sets are refused, and %d accepted: the words meet too seldom", refused, drawn)
	}
}
