// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/check/again"
)

// contract is the workflow that runs the calls of the product against the real GitHub.
const contract = "contracts-github-actions.yml"

// lastRun gives the last run of the contract on main that ended, and nil when there is
// none. An answer that says neither is an error: whoever reads a release would take
// it for the second.
func lastRun(ctx context.Context, client *http.Client, api, repository, token string) (last *Run, err error) {
	address := fmt.Sprintf("%s/repos/%s/actions/workflows/%s/runs?branch=main&status=completed&per_page=1", api, repository, contract)
	tell := func(what string) { _, _ = fmt.Fprintln(os.Stderr, "statement:", what) }
	err = again.Do(ctx, tell, func(ctx context.Context) error {
		last, err = ask(ctx, client, address, token)
		return err
	})
	return last, err
}

func ask(ctx context.Context, client *http.Client, address, token string) (*Run, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	text, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answers %s: %s", response.Status, strings.TrimSpace(string(text)))
	}
	var got struct {
		Runs []struct {
			URL        string `json:"html_url"`
			Commit     string `json:"head_sha"`
			Conclusion string `json:"conclusion"`
			Started    string `json:"run_started_at"`
		} `json:"workflow_runs"`
	}
	switch err := json.NewDecoder(strings.NewReader(string(text))).Decode(&got); {
	case err != nil:
		return nil, fmt.Errorf("read the runs of %s: %w", contract, err)
	case got.Runs == nil:
		return nil, errors.New("the answer of GitHub has no list of runs")
	case len(got.Runs) == 0:
		return nil, nil
	}
	one := got.Runs[0]
	return &Run{URL: one.URL, Commit: one.Commit, Conclusion: one.Conclusion, Started: one.Started}, nil
}
