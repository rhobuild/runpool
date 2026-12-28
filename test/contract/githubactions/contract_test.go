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
	"strings"
	"sync"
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

// ensureSet ensures a scale set through the wrapper and guarantees its
// deletion, even when the test fails midway.
func ensureSet(t *testing.T, gh *githubactions.Client, name string) githubactions.ScaleSet {
	t.Helper()
	intent := &intentRecorder{}
	set, err := gh.EnsureScaleSet(testCtx(t), "", name, 0, false, intent.record)
	if err != nil {
		t.Fatalf("ensure scale set %q: %v", name, err)
	}
	if intent.calls != 1 {
		t.Fatalf("the intention was recorded %d times while creating %q; a create that is not"+
			" written down first cannot be recovered from", intent.calls, name)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := gh.DeleteScaleSet(ctx, set.ID); err != nil {
			t.Errorf("cleanup: delete scale set %d: %v", set.ID, err)
		}
	})
	return set
}

// createScaleSet creates the scale set as described, for a test that needs
// one the product does not make: the adapter makes every other. It
// guarantees the deletion, even when the test fails midway.
func createScaleSet(t *testing.T, c *scaleset.Client, spec *scaleset.RunnerScaleSet) *scaleset.RunnerScaleSet {
	t.Helper()
	name := spec.Name
	created, err := c.CreateRunnerScaleSet(testCtx(t), spec)
	if err != nil {
		t.Fatalf("create scale set %q: %v", name, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// Absence is success only for a set this run deleted on purpose.
		// Every other test here leaves its set to this cleanup and never
		// touches it, so a set missing at cleanup is a set something
		// else removed -- which is worth a failure, and would be
		// swallowed by tolerating absence for all of them.
		if err := c.DeleteRunnerScaleSet(ctx, created.ID); err != nil {
			if !deletedEarly(created.ID) || !hasStatus(err, http.StatusNotFound) {
				t.Errorf("cleanup: delete scale set %d: %v", created.ID, err)
			}
		}
	})
	if created.ID == 0 {
		t.Fatal("created scale set has no id")
	}
	return created
}

// intentRecorder stands in for the controller.s durable record of the
// name it is about to create. Which branch calls it is a property only
// these contracts can observe: the real provider decides whether the name
// is free, and recording the intention on a path that adopts rather than
// one that creates is what turns a refusal into an adoption on the pass
// that follows it.
type intentRecorder struct{ calls int }

func (r *intentRecorder) record() error {
	r.calls++
	return nil
}

// adoption returns a recorder that fails the test if it is ever called.
// Adoption is not a create, and an intention recorded on this path is the
// record that tells a refusal from a crash — written by a pass that had
// nothing to write down.
func adoption(t *testing.T) *intentRecorder {
	t.Helper()
	r := &intentRecorder{}
	t.Cleanup(func() {
		if r.calls != 0 {
			t.Errorf("adopting an existing scale set recorded the intention to create one, %d times", r.calls)
		}
	})
	return r
}

var (
	earlyMu sync.Mutex
	early   = map[int]bool{}
)

func deletedEarly(id int) bool {
	earlyMu.Lock()
	defer earlyMu.Unlock()
	return early[id]
}

// hasStatus reports an answer of GitHub with this status, and not a failure
// to reach it.
func hasStatus(err error, status int) bool {
	e, ok := errors.AsType[*scaleset.RequestResponseError](err)
	return ok && e.Response != nil && e.Response.StatusCode == status
}
