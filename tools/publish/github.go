// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	api     = "https://api.github.com"
	uploads = "https://uploads.github.com" // takes the files of a release
	// apiVersion is a form of the API whose answers have each attestation whole.
	apiVersion = "2022-11-28"

	callLimit   = 30 * time.Second
	uploadLimit = 4 * time.Minute
	answerLimit = 32 << 20
	page        = 100 // the most that GitHub gives in one answer
)

// github is the API of one repository. It asks once: who calls it looks before it
// asks for a write again.
type github struct {
	client     *http.Client
	credential credential
	repository string // OWNER/NAME
}

// stay follows no redirection: a write would become a read, or go to another place.
func stay(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// call sends one request about the repository, with its text when there is one, and
// reads the answer.
func (g github) call(ctx context.Context, method, path string, send, receive any) error {
	var body io.Reader
	if send != nil {
		text, err := json.Marshal(send)
		if err != nil {
			return err
		}
		body = bytes.NewReader(text)
	}
	ctx, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, api+"/repos/"+g.repository+path, body)
	if err != nil {
		return err
	}
	return g.send(request, receive)
}

func (g github) send(request *http.Request, receive any) (err error) {
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("Authorization", "Bearer "+g.credential())
	request.Header.Set("X-GitHub-Api-Version", apiVersion)
	response, err := g.client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }() // it was only read
	what := request.Method + " " + request.URL.Path
	text, err := io.ReadAll(io.LimitReader(response.Body, answerLimit))
	if err != nil {
		return fmt.Errorf("%s: the answer of GitHub was cut: %w", what, late{err})
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		var said struct{ Message string }
		_ = json.NewDecoder(bytes.NewReader(text)).Decode(&said) //nolint:errcheck // a proxy may answer in no JSON, and the status says enough
		return &refusal{what, response.StatusCode, said.Message, response.Header.Get("X-GitHub-Request-Id")}
	}
	if receive == nil {
		return nil
	}
	if err := json.NewDecoder(bytes.NewReader(text)).Decode(receive); err != nil {
		return fmt.Errorf("%s: read the answer of GitHub: %w", what, err)
	}
	return nil
}

// list gives every entry of a list that GitHub cuts in pages.
func list[T any](ctx context.Context, g github, path string) (all []T, err error) {
	for number := 1; ; number++ {
		var some []T
		if err := g.call(ctx, http.MethodGet, fmt.Sprintf("%s?per_page=%d&page=%d", path, page, number), nil, &some); err != nil {
			return nil, err
		}
		if all = append(all, some...); len(some) < page {
			return all, nil
		}
	}
}

// refusal is an answer of GitHub that is no success.
type refusal struct {
	what    string
	status  int
	message string
	id      string // by which GitHub finds the call
}

func (r *refusal) Error() string {
	return fmt.Sprintf("%s: GitHub answers %d %s: %q (request %s)", r.what, r.status, http.StatusText(r.status), r.message, r.id)
}

// Temporary says whether the same call may be answered later.
func (r *refusal) Temporary() bool {
	return r.status >= 500 || r.status == http.StatusTooManyRequests || r.status == http.StatusRequestTimeout
}

// status gives that of a refusal of GitHub, and 0 for any other error and for none.
func status(err error) int {
	if one, ok := errors.AsType[*refusal](err); ok {
		return one.status
	}
	return 0
}
