// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest_test

import (
	"errors"
	"fmt"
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
			fmt.Fprint(w, `{"total_count":2,"repositories":[{"id":7,"full_name":"acme/app"},{"id":8,"full_name":"acme/site"}]}`)
		default:
			t.Errorf("nobody has to ask %s", asked)
		}
	})})
}

const here = `[{"id":5,"account":{"login":"acme"}}]`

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
			want := map[rest.Repository]int64{"acme/app": 7, "acme/site": 8}
			if test.is && (got.ID != 5 || got.Account != "acme" || !maps.Equal(got.Repositories, want)) {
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
