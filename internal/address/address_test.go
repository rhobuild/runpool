// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package address

import (
	"strings"
	"testing"
)

// TestAnAddressIsReadInItsOneForm: what a browser shows and what a clone is
// made from name the same target as the short form does. The host is not
// judged, since an Enterprise Server may have any name.
func TestAnAddressIsReadInItsOneForm(t *testing.T) {
	for raw, want := range map[string]Address{
		"https://github.com/acme/app": {
			Repository, "github.com", "acme", "app", "https://github.com/acme/app"},
		"https://github.com/acme/app.git": {
			Repository, "github.com", "acme", "app", "https://github.com/acme/app"},
		"https://ghe.example.com/acme/app": {
			Repository, "ghe.example.com", "acme", "app", "https://ghe.example.com/acme/app"},
		"https://github.com/acme/": {
			Organization, "github.com", "acme", "", "https://github.com/acme"},
		"https://GitHub.com/Acme": {
			Organization, "github.com", "Acme", "", "https://github.com/Acme"},
		"https://ghe.example.com/acme": {
			Organization, "ghe.example.com", "acme", "", "https://ghe.example.com/acme"},
		"https://acme.ghe.com/team": {
			Organization, "acme.ghe.com", "team", "", "https://acme.ghe.com/team"},
		"https://github.com/orgs/acme": {
			Organization, "github.com", "acme", "", "https://github.com/acme"},
		"https://www.GitHub.com/acme": {
			Organization, "github.com", "acme", "", "https://github.com/acme"},
		"https://www.github.com:443/acme": {
			Organization, "github.com", "acme", "", "https://github.com/acme"},
		"https://github.com:443/acme": {
			Organization, "github.com", "acme", "", "https://github.com/acme"},
		"https://ghe.example.com:/acme": {
			Organization, "ghe.example.com", "acme", "", "https://ghe.example.com/acme"},
		"https://ghe.example.com:8443/acme": {
			Organization, "ghe.example.com:8443", "acme", "", "https://ghe.example.com:8443/acme"},
		"https://ghe.example.com:08443/acme": {
			Organization, "ghe.example.com:8443", "acme", "", "https://ghe.example.com:8443/acme"},
		"https://github.com:0443/acme": {
			Organization, "github.com", "acme", "", "https://github.com/acme"},
		"https://github.com./acme": {
			Organization, "github.com", "acme", "", "https://github.com/acme"},
		"https://GHE_1.example.com.:8443/acme": {
			Organization, "ghe_1.example.com:8443", "acme", "", "https://ghe_1.example.com:8443/acme"},
		"https://[FD00::1]/acme": {
			Organization, "[fd00::1]", "acme", "", "https://[fd00::1]/acme"},
		"https://[fd00::1]:8443/acme": {
			Organization, "[fd00::1]:8443", "acme", "", "https://[fd00::1]:8443/acme"},
		"https://[fd00:0:0:0::0001]/acme": {
			Organization, "[fd00::1]", "acme", "", "https://[fd00::1]/acme"},
		"https://[::ffff:127.0.0.1]/acme": {
			Organization, "127.0.0.1", "acme", "", "https://127.0.0.1/acme"},
		"https://127.0.0.1:65535/acme": {
			Organization, "127.0.0.1:65535", "acme", "", "https://127.0.0.1:65535/acme"},
		"https://www.example.com/acme": {
			Organization, "www.example.com", "acme", "", "https://www.example.com/acme"},
		"https://github.com/enterprises/acme": {
			Enterprise, "github.com", "acme", "", "https://github.com/enterprises/acme"},
		"https://github.com/enterprises/acme_corp": {
			Enterprise, "github.com", "acme_corp", "", "https://github.com/enterprises/acme_corp"},
		"https://github.com/person_acme/app": { // whose account an enterprise manages
			Repository, "github.com", "person_acme", "app", "https://github.com/person_acme/app"},
	} {
		if got, err := Parse(raw); err != nil || got != want {
			t.Errorf("Parse(%q) = %+v, %v; want %+v", raw, got, err, want)
		}
	}
}

// TestWhatNamesNoTargetIsRefused, with its reason: an address that passes and
// names nobody is told much later, by GitHub, as something that is not there.
func TestWhatNamesNoTargetIsRefused(t *testing.T) {
	for raw, says := range map[string]string{
		"":                       "https",
		"github.com/acme":        "https",
		"http://github.com/acme": "https",
		"https:///acme":          "no host",
		"https://github.com/acme?tab=repositories": "query",
		"https://github.com/acme#readme":           "fragment",
		"https://github.com/":                      "<owner>",
		"https://github.com/acme/app/tree/main":    "<owner>",
		"https://github.com/acme/.git":             "<owner>",
		"https://github.com/ac me/app":             "<owner>",
		"https://github.com/acme/a pp":             "<owner>",
		"https://github.com/acme/.":                "<owner>",
		"https://github.com/acme/..":               "<owner>",
		"https://github.com/acme/..git":            "<owner>",
		"https://github.com/acme_corp":             "<owner>",

		// A server has one name here, and each of these is a second one or none.
		"https://github。com/acme":            "letters from a to z",
		"https://ghé.example.com/acme":       "letters from a to z",
		"https://ghe..example.com/acme":      "single dots",
		"https://github.com../acme":          "single dots",
		"https://./acme":                     "an address or a name",
		"https://ghe.example.com:0/acme":     "with a port",
		"https://ghe.example.com:65536/acme": "with a port",

		// Neither can be the name of an owner, so none of these is a repository.
		"https://github.com/orgs":                 "<owner>",
		"https://github.com/orgs/acme.app":        "<owner>",
		"https://github.com/orgs/acme_corp":       "<owner>",
		"https://github.com/enterprises":          "<owner>",
		"https://github.com/enterprises/acme.app": "<owner>",

		"https://github.com/apps/runpool":       "reserved route",
		"https://github.com/marketplace":        "reserved route",
		"https://github.com/notifications":      "reserved route",
		"https://github.com/organizations/acme": "reserved route",
		"https://github.com/Settings/profile":   "reserved route",
		"https://github.com/sponsors/acme":      "reserved route",
		"https://github.com/topics/ci":          "reserved route",
		"https://github.com/users/person":       "reserved route",
	} {
		if got, err := Parse(raw); err == nil {
			t.Errorf("Parse(%q) = %+v; want an error", raw, got)
		} else if !strings.Contains(err.Error(), says) {
			t.Errorf("Parse(%q): %v; want it to say %q", raw, err, says)
		}
	}
}

// TestAnAddressWithAUserIsNotRepeated, nor any other that is refused: a
// password may stand in each part, also where the address cannot be read.
func TestAnAddressWithAUserIsNotRepeated(t *testing.T) {
	const mark = "s3cret"
	for name, raw := range map[string]string{
		"a user":                 "https://" + mark + "@github.com/acme",
		"a password":             "https://user:" + mark + "@github.com/acme",
		"another scheme":         "http://user:" + mark + "@github.com/acme",
		"no scheme":              "user:" + mark + "@github.com/acme",
		"an escape in the host":  "https://user:" + mark + "%40github.com/acme",
		"a space in the address": "https://user:" + mark + " @github.com/acme",
		"a query":                "https://github.com/acme?access_token=" + mark,
		"a fragment":             "https://github.com/acme#" + mark,
		"a longer path":          "https://github.com/acme/app/" + mark,
		"no host":                "https:///" + mark,
		"a page of GitHub":       "https://github.com/settings/" + mark,
	} {
		if got, err := Parse(raw); err == nil {
			t.Errorf("%s: it is read as %+v; want an error", name, got)
		} else if strings.Contains(err.Error(), mark) {
			t.Errorf("%s: the refusal repeats it: %v", name, err)
		}
	}
}

func TestWhichHostsGitHubRuns(t *testing.T) {
	for _, host := range []string{"github.com", "GitHub.com", "www.github.com", "github.localhost", "acme.ghe.com", "eu.GHE.com"} {
		if !GitHubRuns(host) {
			t.Errorf("GitHubRuns(%q) = false", host)
		}
	}
	for _, host := range []string{"gihub.com", "ghe.com", "ghes.internal", "github.com.evil.example", "api.github.com.example",
		"ghe.com.example.org"} {
		if GitHubRuns(host) {
			t.Errorf("GitHubRuns(%q) = true", host)
		}
	}
}
