// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest_test

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// app is an App in a GitHub that has it installed in these places, and that
// numbers each token that it makes.
func app(t *testing.T, places string, tokens http.HandlerFunc) *rest.App {
	t.Helper()
	made := 0
	return rest.NewApp(rest.Fixed("signed-by-the-app"), &http.Client{Transport: served(func(w http.ResponseWriter, r *http.Request) {
		credential := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		want := "token-1"
		if strings.HasPrefix(r.URL.Path, "/app/") {
			want = "signed-by-the-app"
		}
		if credential != want {
			t.Errorf("%s was asked with %q; want %q", r.URL.Path, credential, want)
		}
		switch asked := r.Method + " " + r.URL.RequestURI(); asked {
		case "GET /app/installations":
			fmt.Fprint(w, places)
		case "POST /app/installations/5/access_tokens":
			if tokens != nil {
				tokens(w, r)
				return
			}
			made++
			w.WriteHeader(http.StatusCreated)
			fmt.Fprintf(w, `{"token":"token-%d","expires_at":%q}`, made, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
		case "GET /installation/repositories?per_page=100&page=1":
			fmt.Fprint(w, `{"total_count":2,"repositories":[{"id":7,"node_id":"R_app","full_name":"acme/app"},{"id":8,"node_id":"R_site","full_name":"acme/site"}]}`)
		case "DELETE /installation/token":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("nobody has to ask %s", asked)
		}
	})})
}

const here = `[{"id":5,"account":{"id":3,"node_id":"O_acme","login":"acme"}}]`

// A token lasts an hour. One that ends on the way to GitHub would be refused,
// so the last five minutes of each are not used.
func TestATokenIsRenewedInTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := app(t, here, nil)
		for _, step := range []struct {
			after time.Duration
			want  string
		}{{0, "token-1"}, {55*time.Minute - time.Second, "token-1"}, {time.Second, "token-2"}, {54 * time.Minute, "token-2"}, {2 * time.Hour, "token-3"}} {
			synctest.Sleep(step.after)
			if got, err := a.Token(t.Context()); err != nil || !got.Equal(secret.Hide(step.want)) {
				t.Errorf("at %s it gave another token than %s, %v", time.Now().UTC().Format(time.TimeOnly), step.want, err)
			}
		}
	})
}

// An App that is installed in two places would act in one that nobody meant.
func TestAnAppIsInstalledInOnePlace(t *testing.T) {
	for name, test := range map[string]struct {
		places string
		is     bool
	}{
		"one":  {here, true},
		"none": {`[]`, false},
		"two":  {`[{"id":5,"account":{"login":"acme"}},{"id":6,"account":{"login":"other"}}]`, false},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := app(t, test.places, nil).Installation(t.Context())
			if (err == nil) != test.is {
				t.Fatalf("it gave %+v, %v", got, err)
			}
			if err != nil && !strings.HasPrefix(err.Error(), "GET /app/installations: ") {
				t.Errorf("the error does not name its call: %v", err)
			}
			want := map[rest.Repository]rest.Known{"acme/app": {ID: 7, Node: "R_app"}, "acme/site": {ID: 8, Node: "R_site"}}
			if test.is && (got.ID != 5 || got.Account != "acme" || got.Known != rest.Known{ID: 3, Node: "O_acme"} || !maps.Equal(got.Repositories, want)) {
				t.Errorf("it gave %+v; want the place 5 of acme, with %v", got, want)
			}
		})
	}
}

// Whoever waits has to know it also when the call that is refused is the one
// that makes the token.
func TestARefusedTokenTellsUntilWhen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := app(t, here, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", "40")
			w.WriteHeader(http.StatusForbidden)
		})
		_, err := rest.New(a.Token, nil).Run(t.Context(), repository, run)
		refusal, ok := errors.AsType[*rest.StatusError](err)
		if !ok || refusal.Route != "/app/installations/{installation}/access_tokens" || time.Until(refusal.Until) != 40*time.Second {
			t.Errorf("a token that came too soon gave %v", err)
		}
	})
}

// With no token GitHub would refuse the call that needs it, and that refusal
// would tell of a permission and not of this.
func TestAnAnswerWithNoTokenIsAnError(t *testing.T) {
	a := app(t, here, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{}`)
	})
	if got, err := a.Token(t.Context()); err == nil || !got.IsZero() {
		t.Errorf("an answer with no token gave one, %v", err)
	}
}

// GitHub gives all that the App has to whoever asks for nothing, so what a grant leaves
// unsaid is an error here and asks nothing.
func TestANarrowTokenHasItsGrantAlone(t *testing.T) {
	permissions := map[string]string{"actions": "write", "contents": "read"}
	for name, test := range map[string]struct {
		grant rest.Grant
		sent  string
	}{
		"two repositories": {rest.Grant{Repositories: []rest.Repository{"acme/app", "acme/site"}, Permissions: permissions},
			`{"repositories":["app","site"],"permissions":{"actions":"write","contents":"read"}}`},
		"no repository": {rest.Grant{Permissions: permissions}, ""},
		"no permission": {rest.Grant{Repositories: []rest.Repository{"acme/app"}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			sent := ""
			a := app(t, here, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				sent = strings.TrimSpace(string(body))
				w.WriteHeader(http.StatusCreated)
				fmt.Fprint(w, `{"token":"a-narrow-one"}`)
			})
			got, err := a.Narrow(t.Context(), test.grant)
			if sent != test.sent || (err == nil) != (test.sent != "") || err == nil && !got.Equal(secret.Hide("a-narrow-one")) {
				t.Errorf("it sent %s and gave %v", sent, err)
			}
		})
	}
}

// GitHub reads the name of a repository without its owner, so the token would be one for a
// repository of the account that has the App, and nobody would hear of it.
func TestANarrowTokenIsForTheAccountOfTheApp(t *testing.T) {
	for name, test := range map[string]struct {
		of []rest.Repository
		is bool
	}{
		"in other letters":     {[]rest.Repository{"Acme/app"}, true},
		"of another":           {[]rest.Repository{"other/app"}, false},
		"the second of them":   {[]rest.Repository{"acme/app", "other/site"}, false},
		"with no owner at all": {[]rest.Repository{"app"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := app(t, here, nil).Narrow(t.Context(), rest.Grant{Repositories: test.of, Permissions: map[string]string{"contents": "read"}})
			if (err == nil) != test.is || got.IsZero() == test.is {
				t.Fatalf("it gave %v", err)
			}
			if err != nil && (!strings.Contains(err.Error(), "another account") || strings.Contains(err.Error(), "other/")) {
				t.Errorf("it says %v", err)
			}
		})
	}
}

// A token is ended by itself, and one that GitHub did not end is told.
func TestATokenIsRevoked(t *testing.T) {
	for status, is := range map[int]bool{http.StatusNoContent: true, http.StatusUnauthorized: false, http.StatusBadGateway: false} {
		asked := ""
		c := rest.New(rest.Fixed("of-the-app"), &http.Client{Transport: served(func(w http.ResponseWriter, r *http.Request) {
			asked = r.Method + " " + r.URL.RequestURI() + " " + r.Header.Get("Authorization")
			w.WriteHeader(status)
		})})
		if err := c.Revoke(t.Context()); (err == nil) != is || asked != "DELETE /installation/token Bearer of-the-app" {
			t.Errorf("GitHub was asked %q and answered %d, and it gave %v", asked, status, err)
		}
	}
}

// GitHub refuses a token that ended, so an App that goes on asking makes another one.
func TestAnAppThatEndedItsTokenMakesAnother(t *testing.T) {
	a := app(t, here, nil)
	for i, want := range []string{"token-1", "token-2"} {
		if got, err := a.Token(t.Context()); err != nil || !got.Equal(secret.Hide(want)) {
			t.Fatalf("it gave another token than %s, %v", want, err)
		}
		if i == 0 {
			if err := errors.Join(a.End(t.Context()), a.End(t.Context())); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// The token of one call never takes the place of another with other rights.
func TestANarrowTokenIsOfItsCallAlone(t *testing.T) {
	a := app(t, here, nil)
	grant := rest.Grant{Repositories: []rest.Repository{"acme/app"}, Permissions: map[string]string{"contents": "read"}}
	for i, ask := range []func() (secret.Text, error){
		func() (secret.Text, error) { return a.Token(t.Context()) },
		func() (secret.Text, error) { return a.Narrow(t.Context(), grant) },
		func() (secret.Text, error) { return a.Narrow(t.Context(), grant) },
	} {
		if got, err := ask(); err != nil || !got.Equal(secret.Hide(fmt.Sprintf("token-%d", i+1))) {
			t.Errorf("the call %d was given the token of another, or %v", i+1, err)
		}
	}
	if got, err := a.Token(t.Context()); err != nil || !got.Equal(secret.Hide("token-1")) {
		t.Errorf("the token of the App changed with a narrow one, or %v", err)
	}
}
