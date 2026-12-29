// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/target"
)

// TestGitHubServesAController makes the calls of a controller of version 2 that need no job,
// for a repository and for an organization, in the order in which it makes them. What GitHub
// says of a job is of `go tool check jobs`, which a person starts.
func TestGitHubServesAController(t *testing.T) {
	both := against(t)
	for scope, at := range map[string]target.Scope{"repository": both.Repository, "organization": both.Organization} {
		t.Run(scope, func(t *testing.T) {
			t.Parallel()
			serves(t, newWrapper(t, at), uniqueName(t))
		})
	}
}

func serves(t *testing.T, gh *githubactions.Client, name string) {
	if _, err := gh.Address(testCtx(t)); err != nil {
		t.Error(err)
	}
	groups, err := gh.Groups(testCtx(t))
	first := slices.IndexFunc(groups, func(one githubactions.Group) bool { return one.Default })
	if err != nil || first < 0 {
		t.Fatalf("the runner groups are %+v, %v; want a default one", groups, err)
	}
	group := groups[first]

	set, err := gh.MakeSet(testCtx(t), group.ID, name, []string{name + "-linux", name + "-large"})
	deleted := set.ID == 0
	t.Cleanup(func() {
		ctx, enough := context.WithTimeout(context.Background(), 30*time.Second)
		defer enough()
		if deleted {
			return
		}
		if err := gh.DeleteScaleSet(ctx, set.ID); err != nil {
			t.Errorf("the scale set %d stays: %v", set.ID, err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if found, there, err := gh.SetNamed(testCtx(t), group.ID, name); err != nil || !there || found.ID != set.ID || len(found.Labels) != len(set.Labels) {
		t.Errorf("by its name the set is %+v, %t, %v; want %+v", found, there, err, set)
	}
	if found, there, err := gh.SetByID(testCtx(t), set.ID); err != nil || !there || found.Name != name || !found.Counted || found.Assigned != 0 {
		t.Errorf("by its number the set is %+v, %t, %v; want one with no job", found, there, err)
	}

	session, err := gh.OpenSession(testCtx(t), set.ID, "runpool-contract")
	if err != nil {
		t.Fatal(err)
	}
	// GitHub holds a poll for less than a minute when it has nothing to tell.
	if u, err := session.Poll(testCtx(t), 1); err != nil || u.Unread != nil || u.Assigned != 0 {
		t.Errorf("the first poll brings %+v, %v; want no job", u, err)
	} else if u.ID != 0 {
		if err := session.Handled(testCtx(t), u.ID); err != nil {
			t.Error(err)
		}
	}

	runner := name + "-runner"
	made, err := gh.NewRunner(testCtx(t), set.ID, runner, "_work")
	if err != nil || made.RunnerID == 0 || made.Encoded.IsZero() {
		t.Fatalf("the runner is the number %d, with a credential = %t: %v", made.RunnerID, !made.Encoded.IsZero(), err)
	}
	if id, there, err := gh.RunnerNamed(testCtx(t), runner); err != nil || !there || id != made.RunnerID {
		t.Errorf("by its name the runner is %d, %t, %v; want %d", id, there, err, made.RunnerID)
	}
	if err := gh.RemoveRunner(testCtx(t), made.RunnerID); err != nil {
		t.Error(err)
	}
	if id, there, err := gh.RunnerNamed(testCtx(t), runner); err != nil || there {
		t.Errorf("once it was removed the runner is %d, %t, %v", id, there, err)
	}
	if err := gh.RemoveRunner(testCtx(t), made.RunnerID); !errors.Is(err, githubactions.ErrRunnerNotFound) {
		t.Errorf("a runner that is not there is removed with %v; want %v", err, githubactions.ErrRunnerNotFound)
	}

	if err := session.Leave(testCtx(t)); err != nil {
		t.Error(err)
	}
	if err := gh.DeleteScaleSet(testCtx(t), set.ID); err != nil {
		t.Fatal(err)
	}
	deleted = true
	if found, there, err := gh.SetByID(testCtx(t), set.ID); err != nil || there {
		t.Errorf("once it was deleted the set is %+v, %t, %v", found, there, err)
	}
}
