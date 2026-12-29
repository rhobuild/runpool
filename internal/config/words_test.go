// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/labels"
)

// TestAWordIsTrueAndOfOneProfile: each word that would break it, and where it stands.
func TestAWordIsTrueAndOfOneProfile(t *testing.T) {
	const (
		ofOthers = "other runners have this word too, so it gets no profile alone: it may be a label"
		hosted   = "GitHub has this label for machines of its own, which serve the address on line %d too and get the jobs that ask for it alone: use another word"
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
		"a name that is too long": {
			small(strings.Repeat("a", labels.MaxProfile+1)),
			fmt.Sprintf("profiles[0].name: it has more than %d characters, so the name of its scale set may be too long for GitHub: shorten it", labels.MaxProfile),
		},
		"a name twice, with other capitals": {
			changed(t, "name: large", "name: »Small", "[large]", "[Small]"), "profiles[1].name: line 5 has this name too, and a name gets one profile",
		},
		"a name that is a label of another": {
			large("»SMALL"), "profiles[1].labels[0]: line 5 has it as the name of a profile, which gets that one and no other",
		},
		"a label twice in a profile":      {large("java, »Java"), "profiles[1].labels[1]: line 6 has it already"},
		"a label of all in a profile":     {large("»java") + "everyProfile: {labels: [Java]}\n", "profiles[1].labels[0]: line 13 has it already"},
		"self-hosted as a name":           {small("Self-Hosted"), "profiles[0].name: " + ofOthers},
		"the system as a name":            {small("linux"), "profiles[0].name: " + ofOthers},
		"another system as a name":        {small("windows"), "profiles[0].name: it is not true of this machine, which has linux and x64"},
		"another architecture as a label": {large("»arm64"), "profiles[1].labels[0]: it is not true of this machine, which has linux and x64"},
		"a label of GitHub as a name":     {small("ubuntu-latest"), "profiles[0].name: " + fmt.Sprintf(hosted, 8)},
		"a label of GitHub":               {large("»ubuntu-latest"), "profiles[1].labels[0]: " + fmt.Sprintf(hosted, 9)},
		"a label of GitHub for all":       {every("»Ubuntu-Latest"), "everyProfile.labels[0]: " + fmt.Sprintf(hosted, 8)},
		"a word over the most in all":     {every(words(19) + ", »java"), "everyProfile.labels[19]: " + tooMany},
		"a word over the most in a profile": {
			large(words(17)+", »java, large-disk") + "everyProfile: {labels: [office, linux]}\n", "profiles[1].labels[17]: " + tooMany,
		},
	})
	accepted(t, judged{file: large(words(18)) + "everyProfile: {labels: [linux]}\n"})
}

// TestWhatIsAcceptedWithAWarning, in the order of the file, and with none at a server, which has no
// machines of GitHub.
func TestWhatIsAcceptedWithAWarning(t *testing.T) {
	accepted(t, judged{
		changed(t, "name: large", "name: large, labels: [»ubuntu-gpu]", "/run/person", "/run/person, unsafeFilePermissions: »true") + "everyProfile: {labels: [»self-hosted]}\n",
		"profiles[1].labels[0]: it begins as the labels of GitHub's own machines, which serve the address on line 9 too: it may be one of them some day\n" +
			"credentials[0].unsafeFilePermissions: the file of this credential is used whoever else may read or change it\n" +
			"everyProfile.labels[0]: a job that was written for other machines may come here, since every runner of one's own has this word",
	})
	accepted(t, judged{file: changed(t, "name: large", "name: large, labels: [ubuntu-latest, ubuntu-gpu]",
		"https://github.com/example-company", "https://github.example.com/example-company")})
}
