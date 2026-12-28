// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package target_test

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/target"
)

// itsKey is the name of the one value that is a secret.
const itsKey = "RUNPOOL_CONTRACT_APP_PRIVATE_KEY"

// environment gives the test an environment with each value, but for the ones that other
// has in their place. It gives the values.
func (g *github) environment(other map[string]string) map[string]string {
	g.Helper()
	all := map[string]string{
		"RUNPOOL_CONTRACT_APP_CLIENT_ID": "an-app",
		itsKey:                           string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(g.private)})),
		"RUNPOOL_CONTRACT_REPO_A":        "acme/app",
		"RUNPOOL_CONTRACT_REPO_B":        "acme/site",
		"RUNPOOL_CONTRACT_ARTIFACT_DIR":  filepath.Join(g.TempDir(), "kept"),
	}
	maps.Copy(all, other)
	for name, value := range all {
		g.Setenv(name, value)
	}
	return all
}

func TestTheTargetIsTheOneOfTheEnvironment(t *testing.T) {
	g := newGitHub(t)
	values := g.environment(nil)
	err := g.run(func(of *target.Target, err error) {
		if err != nil {
			t.Fatal(err)
		}
		if of.RepositoryA != "acme/app" || of.RepositoryB != "acme/site" {
			t.Errorf("it is %s and %s", of.RepositoryA, of.RepositoryB)
		}
		if left, there := os.LookupEnv(itsKey); there {
			t.Errorf("the programs that a contract starts find a key of %d bytes", len(left))
		}
		if err := of.Evidence.Keep("one.json", "nothing of a secret"); err != nil {
			t.Error(err)
		}
		if _, err := os.Stat(filepath.Join(values["RUNPOOL_CONTRACT_ARTIFACT_DIR"], "one.json")); err != nil {
			t.Error(err)
		}
		for _, token := range []string{"token-1", "token-2"} {
			if err := of.Evidence.Keep("two.json", "it said "+token); err == nil {
				t.Errorf("the evidence has %s", token)
			}
		}
	})
	if err != nil {
		t.Error(err)
	}
}

// A run of the contract is an hour, so one that lacks two values says both the first time.
func TestAMissingValueStopsTheContract(t *testing.T) {
	names := slices.Sorted(maps.Keys(newGitHub(t).environment(nil)))
	for i, one := range names {
		for _, other := range names[i:] {
			t.Run(one+" and "+other, func(t *testing.T) {
				g := newGitHub(t)
				of := g.environment(map[string]string{one: "", other: ""})
				err := g.refused()
				if errors.Is(err, target.ErrNone) {
					t.Fatalf("it gave %v", err)
				}
				for _, name := range names {
					if said := strings.Contains(err.Error(), name); said != (of[name] == "") {
						t.Errorf("it names %s = %t: %v", name, said, err)
					}
				}
				if strings.Contains(err.Error(), "PRIVATE KEY-----") {
					t.Error("it shows the key")
				}
			})
		}
	}
}

// An environment with nothing is that of every other call, and says what this one needs.
func TestNoTargetIsNoFault(t *testing.T) {
	g := newGitHub(t)
	none := g.environment(nil)
	for name := range none {
		none[name] = ""
	}
	g.environment(none)
	err := g.refused()
	if !errors.Is(err, target.ErrNone) {
		t.Fatalf("it gave %v", err)
	}
	for name := range none {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("it does not name %s: %v", name, err)
		}
	}
}

func TestTheRepositoriesAreTwo(t *testing.T) {
	for name, pair := range map[string][2]string{
		"one twice":             {"acme/app", "acme/app"},
		"no owner":              {"app", "site"},
		"an address":            {"https://github.com/acme/app", "https://github.com/acme/site"},
		"a name that is empty":  {"acme/", "acme/site"},
		"an owner that is none": {"/app", "/site"},
		"with a space":          {"acme/app ", "acme/site"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newGitHub(t)
			g.environment(map[string]string{"RUNPOOL_CONTRACT_REPO_A": pair[0], "RUNPOOL_CONTRACT_REPO_B": pair[1]})
			if err := g.refused(); errors.Is(err, target.ErrNone) || len(g.given) > 0 {
				t.Errorf("it gave %v, and %d tokens were asked for", err, len(g.given))
			}
		})
	}
}
