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
		if of.Organization.URL != "https://github.com/acme" || !of.Organization.Token.Equal(secret.Hide("token-1")) ||
			of.Repository.URL != "https://github.com/acme/app" || !of.Repository.Token.Equal(secret.Hide("token-2")) {
			t.Errorf("the places are %s and %s", of.Organization.URL, of.Repository.URL)
		}
		if run, err := of.Repository.API().Run(t.Context(), "acme/app", 42); err != nil || run.Status != "token-2" {
			t.Errorf("the repository is asked with another token than its own, or %v", err)
		}
	})
	if err != nil {
		t.Error(err)
	}
	want := []asked{
		{[]string{"app", "site"}, map[string]string{"actions": "write", "contents": "read", "organization_self_hosted_runners": "write"}},
		{[]string{"app"}, map[string]string{"actions": "write", "administration": "write", "contents": "read"}},
	}
	if !reflect.DeepEqual(g.given, want) {
		t.Errorf("the tokens were asked for with %+v; want %+v", g.given, want)
	}
}

// A token that GitHub refuses says which one it is and what it was for: a repository that has
// another name now, or a permission that the App lost. The one that was made before it ends.
func TestARefusedTokenLeavesNone(t *testing.T) {
	for broken, says := range map[int]string{
		1: "the token for RUNPOOL_CONTRACT_REPO_A and RUNPOOL_CONTRACT_REPO_B with map[actions:write contents:read organization_self_hosted_runners:write]: ",
		2: "the token for RUNPOOL_CONTRACT_REPO_A with map[actions:write administration:write contents:read]: ",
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

// A repository of another account would be asked with tokens for the one of its name here.
func TestTheRepositoriesAreOfTheOrganizationOfTheApp(t *testing.T) {
	for a, b := range map[string]string{"other/app": "other/site", "acme/app": "other/site", "other/site": "acme/app"} {
		t.Run(a+" and "+b, func(t *testing.T) {
			g := newGitHub(t)
			g.environment(map[string]string{"RUNPOOL_CONTRACT_REPO_A": a, "RUNPOOL_CONTRACT_REPO_B": b})
			if err := g.refused(); len(g.given) > 0 {
				t.Errorf("%d tokens were asked for, and it gave %v", len(g.given), err)
			}
		})
	}
}

func TestTheTokensEndAfterTheContracts(t *testing.T) {
	for name, keeps := range map[string]bool{"they end": false, "GitHub ends none": true} {
		t.Run(name, func(t *testing.T) {
			g := newGitHub(t)
			g.environment(nil)
			g.keeps = keeps
			err := g.run(func(_ *target.Target, err error) {
				if err != nil || len(g.revoked) > 0 {
					t.Errorf("the contracts run with %v, and %q ended before them", err, g.revoked)
				}
			})
			if said := fmt.Sprint(err); (err != nil) != keeps || keeps && (!strings.Contains(said, "of the organization") || !strings.Contains(said, "of the repository")) {
				t.Errorf("it gave %v", err)
			}
			if slices.Sort(g.revoked); !slices.Equal(g.revoked, []string{"token-1", "token-2"}) {
				t.Errorf("GitHub was asked to end %q", g.revoked)
			}
		})
	}
}
