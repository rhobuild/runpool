// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package address

import (
	"strings"
	"testing"
)

// TestAnAddressIsReadInItsOneForm: what a browser shows and what a clone is made from name the same
// target as the short form does, and a server has one name.
func TestAnAddressIsReadInItsOneForm(t *testing.T) {
	for raw, want := range map[string]Address{
		"https://github.com/Acme/app.git":         {Repository, "github.com", "Acme", "app", "https://github.com/Acme/app"},
		"https://github.com/person_acme/app":      {Repository, "github.com", "person_acme", "app", "https://github.com/person_acme/app"}, // whose account an enterprise manages
		"https://www.GitHub.com:0443/acme/":       {Organization, "github.com", "acme", "", "https://github.com/acme"},
		"https://github.com./orgs/acme":           {Organization, "github.com", "acme", "", "https://github.com/acme"},
		"https://ghe.example.com:08443/acme":      {Organization, "ghe.example.com:8443", "acme", "", "https://ghe.example.com:8443/acme"},
		"https://[FD00:0:0:0::0001]:8443/acme":    {Organization, "[fd00::1]:8443", "acme", "", "https://[fd00::1]:8443/acme"},
		"https://[::ffff:127.0.0.1]/acme":         {Organization, "127.0.0.1", "acme", "", "https://127.0.0.1/acme"},
		"https://github.com/enterprises/acme_all": {Enterprise, "github.com", "acme_all", "", "https://github.com/enterprises/acme_all"},
	} {
		if got, err := Parse(raw); err != nil || got != want {
			t.Errorf("Parse(%q) = %+v, %v; want %+v", raw, got, err, want)
		}
	}
}

// TestWhatNamesNoTargetIsRefused, with its reason: an address that passes and names nobody is told much
// later, by GitHub, as something that is not there. The reason repeats nothing of the address, where a
// password may stand.
func TestWhatNamesNoTargetIsRefused(t *testing.T) {
	const mark = "s3cret"
	for raw, says := range map[string]string{
		"https://user:" + mark + " @github.com/acme":   "cannot be read as a URL",
		"https://user:" + mark + "@github.com/acme":    "a user in it",
		"http://github.com/" + mark:                    "https",
		"https:///" + mark:                             "no host",
		"https://github.com/acme?access_token=" + mark: "query",
		"https://github.com/acme#" + mark:              "fragment",
		"https://github.com/settings/" + mark:          "reserved route",
		"https://github.com/acme/app/" + mark:          "<owner>",
		"https://github.com/":                          "<owner>",
		"https://github.com/acme/.git":                 "<owner>",
		"https://github.com/acme/a pp":                 "<owner>",
		"https://github.com/acme/..":                   "<owner>",
		"https://github.com/acme_corp":                 "<owner>",
		"https://github.com/orgs":                      "<owner>",
		"https://github.com/enterprises/acme.app":      "<owner>",

		// A server has one name here, and each of these is a second one or none.
		"https://github。com/acme":            "letters from a to z",
		"https://ghe..example.com/acme":      "single dots",
		"https://ghe.example.com:0/acme":     "with a port",
		"https://ghe.example.com:65536/acme": "with a port",
	} {
		if got, err := Parse(raw); err == nil || !strings.Contains(err.Error(), says) || strings.Contains(err.Error(), mark) {
			t.Errorf("Parse(%q) = %+v, %v; want it refused with %q", raw, got, err, says)
		}
	}
}

func TestWhichHostsGitHubRuns(t *testing.T) {
	for host, want := range map[string]bool{
		"GitHub.com": true, "www.github.com": true, "eu.GHE.com": true,
		"ghe.com": false, "github.com.evil.example": false, "ghe.com.example.org": false,
	} {
		if got := GitHubRuns(host); got != want {
			t.Errorf("GitHubRuns(%q) = %t", host, got)
		}
	}
}
