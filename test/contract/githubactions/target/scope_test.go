// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package target_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/target"
)

// Each token may do what the contracts ask of its place. With more, a contract that holds
// would say nothing of what whoever runs Runpool has to grant.
func TestEachPlaceHasATokenOfItsOwn(t *testing.T) {
	g := newGitHub(t)
	g.environment(nil)
	err := g.run(func(of *target.Target, err error) {
		if err != nil {
			t.Fatal(err)
		}
		if of.Organization.URL != "https://github.com/acme" || !of.Organization.Token.Equal(secret.Hide("token-2")) ||
			of.Repository.URL != "https://github.com/acme/app-a" || !of.Repository.Token.Equal(secret.Hide("token-3")) {
			t.Errorf("the places are %s and %s", of.Organization.URL, of.Repository.URL)
		}
		if run, err := of.Repository.API().Run(t.Context(), of.RepositoryA, 42); err != nil || run.Status != "token-3" {
			t.Errorf("the repository is asked with another token than its own, or %v", err)
		}
	})
	if err != nil {
		t.Error(err)
	}
	want := []asked{
		{nil, map[string]string{"metadata": "read"}}, // it finds the place
		{[]string{"app-a", "app-b"}, map[string]string{"actions": "write", "contents": "read", "organization_self_hosted_runners": "write"}},
		{[]string{"app-a"}, map[string]string{"actions": "write", "administration": "write", "contents": "read"}},
	}
	if !reflect.DeepEqual(g.given, want) {
		t.Errorf("the tokens were asked for with %+v; want %+v", g.given, want)
	}
}

// A token that GitHub refuses says which one it is and what it was for, such as a permission
// that the App lost. Each one that was made before it ends.
func TestARefusedTokenLeavesNone(t *testing.T) {
	for broken, says := range map[int]string{
		1: "GET /installation/repositories?per_page=100&page=1: the token: POST /app/installations/{installation}/access_tokens: ",
		2: "the token for the organization with map[actions:write contents:read organization_self_hosted_runners:write]: ",
		3: "the token for the repository a with map[actions:write administration:write contents:read]: ",
	} {
		t.Run(fmt.Sprint(broken), func(t *testing.T) {
			g := newGitHub(t)
			g.environment(nil)
			g.broken = broken
			if err := g.refused(); !strings.HasPrefix(err.Error(), says) || strings.Contains(err.Error(), "acme") {
				t.Errorf("it gave %v", err)
			}
			if len(g.revoked) != broken-1 {
				t.Errorf("%d tokens were made, and %q ended", broken-1, g.revoked)
			}
		})
	}
}

func TestTheTokensEndAfterTheContracts(t *testing.T) {
	for name, keeps := range map[string]bool{"they end": false, "GitHub ends none": true} {
		t.Run(name, func(t *testing.T) {
			g := newGitHub(t)
			g.environment(nil)
			err := g.run(func(_ *target.Target, err error) {
				if err != nil || len(g.revoked) > 0 {
					t.Errorf("the contracts run with %v, and %q ended before them", err, g.revoked)
				}
				g.keeps = keeps
			})
			for _, one := range []string{"that found the place", "of the organization", "of the repository"} {
				if said := strings.Contains(fmt.Sprint(err), "the token "+one+" still works: "); said != keeps {
					t.Errorf("it says that the token %s still works = %t: %v", one, said, err)
				}
			}
			if slices.Sort(g.revoked); !slices.Equal(g.revoked, []string{"token-1", "token-2", "token-3"}) {
				t.Errorf("GitHub was asked to end %q", g.revoked)
			}
		})
	}
}
