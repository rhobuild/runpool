// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package githubactions_test is the live contract suite for the pinned
// github.com/actions/scaleset client. It verifies organization and repository
// scale sets, JIT runner lifecycle, delivery identity, capacity semantics, and
// authentication failures against explicitly authorized fixtures.
//
// They run against real, explicitly authorized GitHub targets, which the package target
// finds through the App of the environment. With no target each test is skipped. `go tool
// check contract` runs them all and lets none be skipped.
//
// Anybody may read what they say and keep, and the place is private. A test writes a name or
// an error as it is all the same: all that this program writes goes through a door that hides
// them, and so does each file of the evidence. A name in another form, such as its digest, is
// not seen there, so a test writes none.
//
// Every created resource has a unique run-scoped name and is deleted by
// cleanup. An aborted run may leave a scale set at GitHub, tokens that end by
// themselves within the hour, and on the engine its runners with their network,
// which the next call removes.
package githubactions_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/target"
)

// opened is what the contracts of this call run against, and why it is not whole.
var opened struct {
	*target.Target
	err error
}

func TestMain(m *testing.M) {
	code, err := target.Run(context.Background(), http.DefaultClient, func(of *target.Target, err error) int {
		opened.Target, opened.err = of, err
		return m.Run()
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = max(code, 1)
	}
	os.Exit(code)
}

// against gives what the contracts run against. A call that has nothing of it skips them,
// and one that lacks a part fails.
func against(t *testing.T) *target.Target {
	t.Helper()
	if errors.Is(opened.err, target.ErrNone) {
		t.Skip(opened.err)
	}
	if opened.err != nil {
		t.Fatal(opened.err)
	}
	return opened.Target
}

// newClient records the pinned client version in the test log so every
// contract run states exactly which dependency version it exercised.
func newClient(t *testing.T, at target.Scope) *scaleset.Client {
	t.Helper()
	c, err := scaleset.NewClientWithPersonalAccessToken(scaleset.NewClientWithPersonalAccessTokenConfig{
		GitHubConfigURL:     at.URL,
		PersonalAccessToken: at.Token.Reveal(),
		SystemInfo: scaleset.SystemInfo{
			System:    "runpool",
			Version:   clientModuleVersion(),
			Subsystem: "contract-test",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("actions/scaleset %s against %s", clientModuleVersion(), at.URL)
	return c
}

// clientModuleVersion reads the pin from go.mod: test binaries carry no
// dependency list in their build info, and the module file is the source
// of truth anyway. Contract tests always run from the repository, so the
// relative path holds.
func clientModuleVersion() string {
	data, err := os.ReadFile("../../../go.mod")
	if err != nil {
		return "unknown"
	}
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "github.com/actions/scaleset "); ok {
			return strings.TrimSpace(v)
		}
	}
	return "unknown"
}

// uniqueName returns a run-scoped scale-set name so concurrent or
// aborted runs never collide with each other or with real scale sets.
func uniqueName(t *testing.T) string {
	t.Helper()
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return "runpool-ct-" + hex.EncodeToString(b)
}

func testCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func openContractSession(
	t *testing.T,
	ctx context.Context,
	client *scaleset.Client,
	setID int,
	owner string,
) *scaleset.MessageSessionClient {
	t.Helper()
	session, err := client.MessageSessionClient(ctx, setID, owner)
	if err != nil {
		t.Fatalf("open message session for scale set %d: %v", setID, err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := session.Close(closeCtx); err != nil {
			t.Errorf("close message session for scale set %d: %v", setID, err)
		}
	})
	return session
}

// newWrapper builds the production adapter the org/repo tests exercise,
// so internal/githubactions is tried by the same live suite
// that pins the upstream contract.
func newWrapper(t *testing.T, at target.Scope) *githubactions.Client {
	t.Helper()
	gh, err := githubactions.NewClient(githubactions.ClientConfig{
		ConfigURL:  at.URL,
		Credential: credential.Secret{Token: at.Token},
		Subsystem:  "contract-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("actions/scaleset %s against %s", clientModuleVersion(), at.URL)
	return gh
}

// makeSet makes a scale set in the default group as the product does, with its name as its
// one label, and guarantees its deletion, even when the test fails midway.
func makeSet(t *testing.T, gh *githubactions.Client, name string) githubactions.Set {
	t.Helper()
	set, err := gh.MakeSet(testCtx(t), defaultGroup(t, gh), name, []string{name})
	if set.ID != 0 { // one that comes with an error is at GitHub too
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := gh.DeleteScaleSet(ctx, set.ID); err != nil {
				t.Errorf("cleanup: delete scale set %d: %v", set.ID, err)
			}
		})
	}
	if err != nil {
		t.Fatalf("make the scale set %q: %v", name, err)
	}
	return set
}

// defaultGroup gives the number of the runner group that every address has.
func defaultGroup(t *testing.T, gh *githubactions.Client) int {
	t.Helper()
	groups, err := gh.Groups(testCtx(t))
	first := slices.IndexFunc(groups, func(one githubactions.Group) bool { return one.Default })
	if err != nil || first < 0 {
		t.Fatalf("the runner groups are %+v, %v; want a default one", groups, err)
	}
	return groups[first].ID
}
