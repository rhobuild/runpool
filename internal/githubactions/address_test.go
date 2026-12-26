// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"net/http"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// first keeps where the first request goes, and finds nothing there.
type first struct {
	given
	at string
}

func (f *first) RoundTrip(req *http.Request) (*http.Response, error) {
	if f.at == "" {
		f.at = req.URL.String()
	}
	return f.given.RoundTrip(req)
}

// TestTheClientOfGitHubReadsAnAddressAsWeDo: it reads the address again by
// itself, for the scope and for the place of the API. Its first request is for
// a token to register runners with, and shows both.
func TestTheClientOfGitHubReadsAnAddressAsWeDo(t *testing.T) {
	calls := map[address.Scope]func(address.Address) string{
		address.Repository:   func(a address.Address) string { return "/repos/" + a.Owner + "/" + a.Repository },
		address.Organization: func(a address.Address) string { return "/orgs/" + a.Owner },
		address.Enterprise:   func(a address.Address) string { return "/enterprises/" + a.Owner },
	}
	for _, raw := range []string{
		"https://github.com/acme/app.git",
		"https://github.com/orgs/acme",
		"https://github.com/Enterprises/acme",
		"https://GitHub.localhost/acme",
		"https://eu.GHE.com/acme/app",
		"https://ghe.com/acme",
		"https://ghe.example.com/enterprises/acme",
		"https://github.com.example.org/acme/app",
	} {
		a, err := address.Parse(raw)
		if err != nil {
			t.Fatalf("Parse(%q): %v", raw, err)
		}
		api := "https://" + a.Host + "/api/v3"
		if address.GitHubRuns(a.Host) {
			api = "https://api." + a.Host
		}
		transport := &first{}
		client, err := NewClient(ClientConfig{ConfigURL: a.URL, Credential: credential.Secret{Token: secret.Hide("t0ken")}, Transport: transport})
		if err != nil {
			t.Fatalf("a client for %q: %v", a.URL, err)
		}
		if err := client.RemoveRunner(t.Context(), 5); err == nil {
			t.Errorf("%q: a call that found nothing is no error", raw)
		}
		if want := api + calls[a.Scope](a) + "/actions/runners/registration-token"; transport.at != want {
			t.Errorf("%q is read as %+v, and the client asks %q; want %q", raw, a, transport.at, want)
		}
	}
}
