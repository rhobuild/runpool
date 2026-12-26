// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	dispatches = "/repos/{repository}/actions/workflows/{file}/dispatches"
	oneRun     = "/repos/{repository}/actions/runs/{run}"
)

// Run is how a run of a workflow stands.
type Run struct {
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"` // empty until the run ends
}

// Dispatch starts a workflow of the branch main, by the name of its file, and
// gives the number of its run. By that number a caller cancels its own run and
// no other.
func (c *Client) Dispatch(ctx context.Context, repo Repository, file string, inputs map[string]string) (int64, error) {
	var started struct {
		Run int64 `json:"workflow_run_id"`
	}
	err := c.call(ctx, http.MethodPost, dispatches,
		strings.NewReplacer("{repository}", string(repo), "{file}", url.PathEscape(file)),
		// This version of the API tells the run only when it is asked to.
		map[string]any{"ref": "main", "inputs": inputs, "return_run_details": true}, &started)
	if err == nil && started.Run == 0 {
		err = fmt.Errorf("%s %s: GitHub started a run and did not say which", http.MethodPost, dispatches)
	}
	return started.Run, err
}

// Run reads one run.
func (c *Client) Run(ctx context.Context, repo Repository, run int64) (Run, error) {
	var now Run
	err := c.call(ctx, http.MethodGet, oneRun, runOf(repo, run), nil, &now)
	return now, err
}

// Cancel ends one run. It is no error that the run had ended by itself.
func (c *Client) Cancel(ctx context.Context, repo Repository, run int64) error {
	err := c.call(ctx, http.MethodPost, oneRun+"/cancel", runOf(repo, run), nil, nil)
	if refusal, ok := errors.AsType[*StatusError](err); ok && refusal.Status == http.StatusConflict {
		return nil
	}
	return err
}

func runOf(repo Repository, run int64) *strings.Replacer {
	return strings.NewReplacer("{repository}", string(repo), "{run}", strconv.FormatInt(run, 10))
}
