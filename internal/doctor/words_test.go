// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package doctor

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/config"
)

// TestALabelIsToldByWhatItGets at one address or at that of its organization, and as a warning when it
// opens a network or gets nobody. What a profile names is open to the others by a wider range, or by the option
// that opens the private networks to all, but for this machine itself. Capitals of an address say nothing.
func TestALabelIsToldByWhatItGets(t *testing.T) {
	const one, two, organization = "https://github.com/acme/one", "https://github.com/acme/two", "https://github.com/Acme"
	for name, tc := range map[string]struct {
		profiles []string // what each has beside its name, in the order of a, b and c
		targets  map[string]string
		want     []string
	}{
		"of two at one address": {[]string{"labels: [java, x64]", "labels: [Java, big, x64]", "labels: [big, x64]"}, map[string]string{one: "a, b", two: "c"},
			[]string{"good a job that asks for java or x64 alone gets any of a, b"}},
		"of a repository and its organization": {[]string{"labels: [java, x64]", "labels: [java, x64]"}, map[string]string{one: "a", organization: "b"},
			[]string{"good a job that asks for java or x64 alone gets any of a, b"}},
		"of a profile that opens a private range": {[]string{"labels: [java, x64]", "labels: [java, x64], allowPrivateCIDRs: [10.0.8.0/24]"}, map[string]string{one: "a, b"},
			[]string{"warning a job that asks for java or x64 alone gets any of a, b, and b reaches 10.0.8.0/24."}},
		"of a range inside a wider one": {[]string{"labels: [java, x64], allowPrivateCIDRs: [10.0.0.0/8]", "labels: [java, x64], allowPrivateCIDRs: [10.0.8.0/24]"}, map[string]string{one: "a, b"},
			[]string{"warning a job that asks for java or x64 alone gets any of a, b, and a reaches 10.0.0.0/8, and b reaches 10.0.8.0/24 also where that is this machine or a network of its engine."}},
		"of what is open to all": {[]string{"labels: [java, x64]", "labels: [java, x64], allowPrivateCIDRs: [10.0.8.0/24, 100.64.1.0/24]" + "}\nnetwork: {unsafePrivateNetworks: true"}, map[string]string{one: "a, b"},
			[]string{"warning a job that asks for java or x64 alone gets any of a, b, and b reaches 10.0.8.0/24 also where that is this machine or a network of its engine, and b reaches 100.64.1.0/24."}},
		"of the architecture, on some": {[]string{"labels: [amd64]", ""}, map[string]string{one: "a", two: "b"},
			[]string{"warning amd64 is true of the whole machine, and a job that asks for [b, amd64] gets nobody"}},
		"none": {[]string{""}, map[string]string{one: "a"}, []string{"good none is the system or the architecture of this machine."}},
	} {
		t.Run(name, func(t *testing.T) {
			text := "apiVersion: runpool.rhobuild.com/v2\nisolation: none\nreserve: {cpu: 1, memory: 1GiB, freeDisk: 1GiB}\nprofiles:\n"
			for i, has := range tc.profiles {
				text += fmt.Sprintf("  - {name: %c, cpu: 1, memory: 1GiB, %s}\n", 'a'+i, has)
			}
			text += "targets:\n"
			for at, profiles := range tc.targets {
				group := ""
				if at == organization {
					group = "runnerGroup: Default, "
				}
				text += "  - {urls: [" + at + "], " + group + "credential: token, profiles: [" + profiles + "]}\n"
			}
			f, err := config.Parse("config.yaml", []byte(text+"credentials: [{name: token, githubTokenFile: /run/token}]\n"), "amd64")
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			words(f, "amd64", func(one Finding) { got = append(got, string(one.Verdict)+" "+one.Message) })
			same := len(got) == len(tc.want)
			for i := 0; same && i < len(got); i++ {
				same = strings.HasPrefix(got[i], tc.want[i])
			}
			if !same {
				t.Errorf("it says\n%s\nand has to say\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}
