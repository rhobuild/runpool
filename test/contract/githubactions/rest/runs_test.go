// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// Nobody can cancel a run whose number is not known.
func TestADispatchThatDoesNotNameItsRunFails(t *testing.T) {
	for name, answer := range map[string]struct {
		status int
		body   string
	}{
		"an answer with no body":   {http.StatusNoContent, ""},
		"an answer with no number": {http.StatusOK, `{"run_url":"https://api.github.com/repos/acme/app/actions/runs/42"}`},
	} {
		t.Run(name, func(t *testing.T) {
			started, err := answering(t, answer.status, answer.body).Dispatch(t.Context(), repository, workflow, nil)
			if err == nil || !strings.HasPrefix(err.Error(), "POST /repos/{repository}/actions/workflows/{file}/dispatches: ") {
				t.Errorf("it gave the run %d, %v", started, err)
			}
		})
	}
}

// Who asks for a token may be refused too, and this says nothing of the run.
func TestARefusedTokenCancelsNoRun(t *testing.T) {
	refused := &rest.StatusError{Method: http.MethodPost, Route: "/a/token", Status: http.StatusConflict}
	c := github(t, func(context.Context) (secret.Text, error) { return secret.Text{}, refused }, nil)
	if err := c.Cancel(t.Context(), repository, run); !errors.Is(err, refused) {
		t.Errorf("a run that nobody asked to cancel gave %v", err)
	}
}

// A run that had ended has nothing to cancel. Any other refusal leaves a run
// that goes on.
func TestWhatCancelsARun(t *testing.T) {
	for name, test := range map[string]struct {
		status  int
		refused bool
	}{
		"it goes on":             {http.StatusAccepted, false},
		"it had ended":           {http.StatusConflict, false},
		"it is not there":        {http.StatusNotFound, true},
		"GitHub is out of order": {http.StatusInternalServerError, true},
	} {
		t.Run(name, func(t *testing.T) {
			err := answering(t, test.status, `{}`).Cancel(t.Context(), repository, run)
			if _, refused := errors.AsType[*rest.StatusError](err); refused != test.refused || !refused && err != nil {
				t.Errorf("a %d gave %v", test.status, err)
			}
		})
	}
}
