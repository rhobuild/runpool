// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
)

// questions are all that a Keeper asks of a target.
var questions = map[string]func(ctx context.Context, g scalesets.GitHub) error{
	"the id of the target": func(ctx context.Context, g scalesets.GitHub) error { _, err := g.TargetGitHubID(ctx); return err },
	"the groups":           func(ctx context.Context, g scalesets.GitHub) error { _, err := g.Groups(ctx); return err },
	"a new set": func(ctx context.Context, g scalesets.GitHub) error {
		_, err := g.MakeSet(ctx, 1, "new", []string{"java"})
		return err
	},
	"a set by its name": func(ctx context.Context, g scalesets.GitHub) error {
		_, _, err := g.SetNamed(ctx, 1, "set")
		return err
	},
	"a set by its id":  func(ctx context.Context, g scalesets.GitHub) error { _, _, err := g.SetByID(ctx, 1); return err },
	"the end of a set": func(ctx context.Context, g scalesets.GitHub) error { return g.DeleteSet(ctx, 1) },
}

// TestEachRefusalHasItsStatus and GitHub's id of the call, whatever was asked. Only one of 429
// asks to wait. A silence has the status zero, and no id.
func TestEachRefusalHasItsStatus(t *testing.T) {
	t.Parallel()
	const silence = 0
	for _, status := range []int{401, 403, 404, 409, 422, 429, 500, 501, 503, silence} {
		name, fault, id := strconv.Itoa(status), simulator.Always(status), "ABCD:1234"
		if status == silence {
			name, fault, id = "silence", simulator.Never(), ""
		}
		t.Run(name, func(t *testing.T) {
			meet(t, nil, func(h *hub) {
				h.github.Break(simulator.Everything, fault)
				h.changes = func(r *http.Response) { r.Header.Set("X-GitHub-Request-Id", id) }
				g := h.at(organization)
				for what, ask := range questions {
					err := ask(h.Context(), g)
					failed, _ := errors.AsType[*scalesets.Failure](err)
					_, asks := errors.AsType[*runners.Limited](err)
					if failed == nil || failed.Status != status || failed.Request != id || asks != (status == 429) {
						h.Errorf("%s: %v is the failure %+v, and asks to wait: %t", what, err, failed, asks)
					}
					h.shows(err)
				}
				if rests := h.accounts.Hold("token").Until().After(time.Now()); rests != (status == 429) {
					h.Errorf("the credential rests: %t", rests)
				}
			})
		})
	}
}

// TestAnyAnswerMayAskToWait: the credential rests for as long as GitHub says.
func TestAnyAnswerMayAskToWait(t *testing.T) {
	t.Parallel()
	for _, status := range []int{403, 429, 500, 501, 503} {
		for what, ask := range questions {
			t.Run(fmt.Sprint(status, " to ", what), func(t *testing.T) {
				meet(t, nil, func(h *hub) {
					h.github.Break(simulator.Everything, simulator.Always(status))
					h.changes = func(r *http.Response) { r.Header.Set("Retry-After", "1200") }
					err := ask(h.Context(), h.at(organization))
					limit, asks := errors.AsType[*runners.Limited](err)
					if !asks || limit.For != 20*time.Minute {
						h.Errorf("%v asks to wait: %+v", err, limit)
					}
					if rests := time.Until(h.accounts.Hold("token").Until()); rests != 20*time.Minute {
						h.Errorf("the credential rests for %s", rests)
					}
				})
			})
		}
	}
}

// broken is an answer that cannot be read to its end.
type broken struct{ io.ReadCloser }

func (broken) Read([]byte) (int, error) { panic("the client broke") }

// TestAMistakeIsNoAnswerOfGitHub: it has no status, by which its server would be taken for silent
// or its credential for refused.
func TestAMistakeIsNoAnswerOfGitHub(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		behaves func(*simulator.Behavior)
		makes   func(h *hub) (scalesets.Set, error)
		kind    error
	}{
		"no label is asked for": {nil, func(h *hub) (scalesets.Set, error) {
			return h.at(organization).MakeSet(h.Context(), 1, "set", nil)
		}, githubactions.ErrFailed},
		"the client breaks over a refusal": {nil, func(h *hub) (scalesets.Set, error) {
			h.github.Break(simulator.Everything, simulator.Always(http.StatusForbidden))
			h.changes = func(r *http.Response) { r.Body = broken{r.Body} }
			defer h.pass(time.Hour) // what the client had begun ends by its own time
			return h.at(organization).MakeSet(h.Context(), 1, "set", []string{"java"})
		}, githubactions.ErrBroken},
		"a stop": {nil, func(h *hub) (scalesets.Set, error) {
			h.github.Break(simulator.Create, simulator.Never())
			ctx, stop := context.WithCancel(h.Context())
			time.AfterFunc(time.Second, stop)
			return h.at(organization).MakeSet(ctx, 1, "set", []string{"java"})
		}, context.Canceled},
		"the time of who asks": {nil, func(h *hub) (scalesets.Set, error) {
			h.github.Break(simulator.Create, simulator.Never())
			ctx, stop := context.WithTimeout(h.Context(), time.Second)
			defer stop()
			return h.at(organization).MakeSet(ctx, 1, "set", []string{"java"})
		}, context.DeadlineExceeded},
		"other labels": {func(b *simulator.Behavior) { b.DropsLabels = true }, func(h *hub) (scalesets.Set, error) {
			return h.at(organization).MakeSet(h.Context(), 1, "set", []string{"java"})
		}, githubactions.ErrLabelsDropped},
	} {
		t.Run(name, func(t *testing.T) {
			meet(t, tc.behaves, func(h *hub) {
				set, err := tc.makes(h)
				if !errors.Is(err, tc.kind) {
					h.Fatalf("the error is %v; want “%v”", err, tc.kind)
				}
				if failed, is := errors.AsType[*scalesets.Failure](err); is {
					h.Errorf("%v is a failure of GitHub with the status %d", err, failed.Status)
				}
				if made := set.GitHubID != 0; made != (name == "other labels") {
					h.Errorf("the set %+v is given with %v", set, err)
				}
				h.shows(err)
			})
		})
	}
}
