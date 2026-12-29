// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
)

// TestEachScopeHasItsSets: a set is made, found and deleted at a repository, an organization and
// an enterprise.
func TestEachScopeHasItsSets(t *testing.T) {
	t.Parallel()
	meet(t, nil, func(h *hub) {
		for _, address := range []string{"acme/app", "acme", "enterprises/umbrella"} {
			group := scalesets.RunnerGroup{GitHubID: 1, Name: "Default", Default: true}
			groups, githubID := []scalesets.RunnerGroup{group}, int64(0)
			if address != "acme/app" {
				h.github.Group(address, simulator.RunnerGroup{Name: "ci"})
				groups = append(groups, scalesets.RunnerGroup{GitHubID: 2, Name: "ci"})
			}
			if address != "enterprises/umbrella" {
				githubID = h.github.Number(address)
			}
			g, in := h.at("https://github.com/"+address), groups[len(groups)-1].GitHubID
			if got, err := g.TargetGitHubID(h.Context()); err != nil || got != githubID {
				h.Errorf("the id of %s is %d, %v; want %d", address, got, err, githubID)
			}
			if got, err := g.Groups(h.Context()); err != nil || !slices.Equal(got, groups) {
				h.Errorf("the groups of %s are %+v, %v; want %+v", address, got, err, groups)
			}
			made, err := g.MakeSet(h.Context(), in, "set", []string{"java", "large"})
			want := scalesets.Set{GitHubID: made.GitHubID, RunnerGroupGitHubID: in, Name: "set", Labels: []string{"java", "large"}}
			if err != nil || made.GitHubID == 0 || !reflect.DeepEqual(made, want) {
				h.Errorf("%s has made %+v, %v; want %+v", address, made, err, want)
			}
			if got, found, err := g.SetNamed(h.Context(), in, "set"); err != nil || !found || !reflect.DeepEqual(got, want) {
				h.Errorf("by its name %s has %+v, %t, %v; want %+v", address, got, found, err, want)
			}
			if got, found, err := g.SetByID(h.Context(), made.GitHubID); err != nil || !found || !reflect.DeepEqual(got, want) {
				h.Errorf("by its id %s has %+v, %t, %v; want %+v", address, got, found, err, want)
			}
			if err := g.DeleteSet(h.Context(), made.GitHubID); err != nil {
				h.Errorf("the set of %s stays: %v", address, err)
			}
			if got, found, err := g.SetByID(h.Context(), made.GitHubID); err != nil || found {
				h.Errorf("after its end %s has %+v, %t, %v", address, got, found, err)
			}
		}
	})
}

// TestTheDefaultGroupIsTheOneThatGitHubSays, whatever its id is.
func TestTheDefaultGroupIsTheOneThatGitHubSays(t *testing.T) {
	t.Parallel()
	meet(t, nil, func(h *hub) {
		h.github.Group("acme", simulator.RunnerGroup{Name: "ci"})
		h.says(`"default":true`, `"default":false`, `"default":false`, `"default":true`)
		got, err := h.at(organization).Groups(h.Context())
		if want := []scalesets.RunnerGroup{{GitHubID: 1, Name: "Default"}, {GitHubID: 2, Name: "ci", Default: true}}; err != nil || !slices.Equal(got, want) {
			h.Errorf("the groups are %+v, %v; want %+v", got, err, want)
		}
	})
}

// TestASetThatUpdatesItsRunnersIsSaid, as it is found and as it is made. One that is made so is
// given with the error, since GitHub has it.
func TestASetThatUpdatesItsRunnersIsSaid(t *testing.T) {
	t.Parallel()
	meet(t, nil, func(h *hub) {
		g := h.at(organization)
		h.github.Break(simulator.Create, simulator.Without(1, "runnerSetting"))
		set, err := g.MakeSet(h.Context(), 1, "set", []string{"java"})
		if err == nil || set.GitHubID == 0 || !set.Updates {
			h.Fatalf("it is made as %+v, %v; want one that updates its runners, and an error", set, err)
		}
		if failed, is := errors.AsType[*scalesets.Failure](err); is {
			h.Errorf("%v is a failure of GitHub with the status %d", err, failed.Status)
		}
		h.says(`"disableUpdate":true`, `"disableUpdate":false`, `"name":"set"`, `"name":"Another"`, `"name":"java"`, `"name":"go"`)
		want := scalesets.Set{GitHubID: set.GitHubID, RunnerGroupGitHubID: 1, Name: "Another", Labels: []string{"go"}, Updates: true}
		if got, found, err := g.SetNamed(h.Context(), 1, "set"); err != nil || !found || !reflect.DeepEqual(got, want) {
			h.Errorf("by its name it is %+v, %t, %v; want %+v", got, found, err, want)
		}
		if got, found, err := g.SetByID(h.Context(), set.GitHubID); err != nil || !found || !reflect.DeepEqual(got, want) {
			h.Errorf("by its id it is %+v, %t, %v; want %+v", got, found, err, want)
		}
	})
}

// TestASetWhoseAnswerIsLostIsThere: it is asked for once, and found by its name.
func TestASetWhoseAnswerIsLostIsThere(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fault  simulator.Fault
		status int
	}{
		"a failure":            {simulator.Done(1, 501), 501},
		"half an answer":       {simulator.Cut(1), 0},
		"an answer with no id": {simulator.Without(1, "id"), 200},
	} {
		t.Run(name, func(t *testing.T) {
			meet(t, nil, func(h *hub) {
				g := h.at(organization)
				h.github.Break(simulator.Create, tc.fault)
				set, err := g.MakeSet(h.Context(), 1, "set", []string{"java"})
				if failed, is := errors.AsType[*scalesets.Failure](err); !is || failed.Status != tc.status || set.GitHubID != 0 {
					h.Errorf("it is told as %+v, %v; want no set and the status %d", set, err, tc.status)
				}
				if n := h.calls(simulator.Create); n != 1 {
					h.Errorf("GitHub was asked %d times for the set", n)
				}
				if set, found, err := g.SetNamed(h.Context(), 1, "set"); err != nil || !found || set.GitHubID == 0 {
					h.Errorf("by its name it is %+v, %t, %v", set, found, err)
				}
			})
		})
	}
}

// TestAGroupThatIsGoneTakesNoSet, and has none.
func TestAGroupThatIsGoneTakesNoSet(t *testing.T) {
	t.Parallel()
	meet(t, nil, func(h *hub) {
		g := h.at(organization)
		set, err := g.MakeSet(h.Context(), 7, "set", []string{"java"})
		if failed, is := errors.AsType[*scalesets.Failure](err); !is || failed.Status != 404 || set.GitHubID != 0 {
			h.Errorf("a set in it is told as %+v, %v; want a 404", set, err)
		}
		if set, found, err := g.SetNamed(h.Context(), 7, "set"); err != nil || found {
			h.Errorf("it has the set %+v, %t, %v", set, found, err)
		}
	})
}

// TestADeletionIsOverWhenTheSetIsGone, and not when GitHub does not find the target or says
// nothing of the set.
func TestADeletionIsOverWhenTheSetIsGone(t *testing.T) {
	t.Parallel()
	type faults map[simulator.Route]simulator.Fault
	const over = -1
	lost := simulator.Done(1, 404)
	for name, tc := range map[string]struct {
		faults faults
		status int // of the failure, or that it is over
		waits  bool
	}{
		"its answer was lost":         {faults{simulator.Delete: simulator.Done(1, 503)}, over, false},
		"somebody else deleted it":    {faults{simulator.Delete: lost}, over, false},
		"it is there":                 {faults{simulator.Delete: simulator.Always(404)}, 404, false},
		"the target is not there":     {faults{simulator.Everything: simulator.Always(404)}, 404, false},
		"nobody says if it is there":  {faults{simulator.Delete: lost, simulator.Find: simulator.Always(501)}, 501, false},
		"then nobody answers":         {faults{simulator.Delete: lost, simulator.Find: simulator.Never()}, 0, false},
		"GitHub asks to wait instead": {faults{simulator.Delete: lost, simulator.Find: simulator.Limited(1, time.Hour)}, 429, true},
	} {
		t.Run(name, func(t *testing.T) {
			meet(t, nil, func(h *hub) {
				set, err := h.at(organization).MakeSet(h.Context(), 1, "set", []string{"java"})
				if err != nil {
					h.Fatal(err)
				}
				h.accounts, h.file = accountsOf(h.T, h, simulator.Token) // which has no token of the service yet
				for route, fault := range tc.faults {
					h.github.Break(route, fault)
				}
				err = h.at(organization).DeleteSet(h.Context(), set.GitHubID)
				failed, is := errors.AsType[*scalesets.Failure](err)
				if is != (err != nil) || is != (tc.status != over) || is && failed.Status != tc.status {
					h.Errorf("it is told as %v, a failure %+v; want one of %d", err, failed, tc.status)
				}
				if _, asks := errors.AsType[*runners.Limited](err); asks != tc.waits {
					h.Errorf("%v asks to wait: %t", err, asks)
				}
				if both := strings.Contains(fmt.Sprint(err), "the deletion said: "); both != (is && name != "it is there") {
					h.Errorf("%v says how the deletion failed too: %t", err, both)
				}
			})
		})
	}
}

// TestATargetIsAskedByTheSecretOfThatMoment: who asks about it stays the same for a whole pass
// over the sets, and its file gets another secret meanwhile. Who is refused hears too what is
// wrong with the file.
func TestATargetIsAskedByTheSecretOfThatMoment(t *testing.T) {
	t.Parallel()
	meet(t, nil, func(h *hub) {
		h.accounts, h.file = accountsOf(h.T, h, revoked)
		g := h.at(organization)
		const noOther = "its file gives no other"
		refused := func(file bool) {
			h.Helper()
			_, err := g.TargetGitHubID(h.Context())
			if failed, is := errors.AsType[*scalesets.Failure](err); !is || failed.Status != 401 {
				h.Fatalf("the refusal is told as %v; want a 401", err)
			}
			if told := strings.Contains(err.Error(), noOther); told != file {
				h.Errorf("%v says that the file is to blame: %t; want %t", err, told, file)
			}
			h.shows(err)
			h.pass(10 * time.Second)
		}
		refused(false)
		if err := os.Remove(h.file); err != nil {
			h.Fatal(err)
		}
		refused(true)
		put(h.T, h.file, simulator.Token)
		if _, err := g.TargetGitHubID(h.Context()); err != nil {
			h.Errorf("with the new secret: %v", err)
		}
	})
}

// TestATargetIsAskedByAnotherClientAfterARefusal, when the secret is the same: the client keeps what
// GitHub gave it for an hour, and GitHub may end that before.
func TestATargetIsAskedByAnotherClientAfterARefusal(t *testing.T) {
	t.Parallel()
	meet(t, nil, func(h *hub) {
		g := h.at(organization)
		for _, refused := range []bool{false, true, false} {
			_, _, err := g.SetNamed(h.Context(), 1, "set")
			if failed, is := errors.AsType[*scalesets.Failure](err); is != refused || is && failed.Status != 401 || !is && err != nil {
				h.Errorf("it is told as %v; want a refusal: %t", err, refused)
			}
			if !refused {
				h.pass(20 * time.Minute)
				h.github.ExpireTenant()
			}
		}
	})
}

// TestACredentialThatCannotBeUsedIsSaidAtOnce, before GitHub is asked for anything.
func TestACredentialThatCannotBeUsedIsSaidAtOnce(t *testing.T) {
	t.Parallel()
	meet(t, nil, func(h *hub) {
		for name, tc := range map[string]string{"gone": "no credential", "token": ""} {
			g, err := Targets{h.accounts}.At(h.Context(), name, organization)
			if (err == nil) != (tc == "") || (g == nil) != (tc != "") || err != nil && !strings.Contains(err.Error(), tc) {
				h.Errorf("by the credential %s: %v, %v", name, g, err)
			}
		}
		if n := len(h.github.Calls()); n != 0 {
			h.Errorf("GitHub was asked %d times", n)
		}
	})
}

// TestAQuestionWithNoAnswerHoldsNoOther by the same credential.
func TestAQuestionWithNoAnswerHoldsNoOther(t *testing.T) {
	t.Parallel()
	meet(t, nil, func(h *hub) {
		g := h.at(organization)
		h.github.Break(simulator.Address, simulator.Never())
		hangs := make(chan error)
		go func() { _, err := g.TargetGitHubID(h.Context()); hangs <- err }()
		h.pass(time.Second)
		began := time.Now()
		for _, url := range []string{organization, "https://github.com/umbrella"} {
			if _, err := h.at(url).Groups(h.Context()); err != nil || !time.Now().Equal(began) {
				h.Errorf("%s answered after %s: %v", url, time.Since(began), err)
			}
		}
		if err := <-hangs; err == nil || time.Since(began) != 29*time.Second {
			h.Errorf("the other one ended after %s: %v", time.Since(began), err)
		}
	})
}
