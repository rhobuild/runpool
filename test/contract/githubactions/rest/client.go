// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package rest asks GitHub's REST API what the contracts need of it: to start
// a workflow, to follow and to cancel its run, what file is installed, where an
// App is, and how runners and their groups stand. Its errors tell the call and
// what came of it, and never the name of a repository or the words of an answer,
// since they go to public logs.
package rest

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

const (
	host    = "api.github.com"
	api     = "https://" + host
	version = "2022-11-28"
	// limit ends a call, with the reading of its answer.
	limit = 30 * time.Second
	// most is how many bytes of an answer are read.
	most = 1 << 20
)

// Client asks with the one credential that it is given. A computer may have
// others, and a call with one of those would act as somebody else.
type Client struct {
	tokens TokenSource
	http   *http.Client
}

// TokenSource gives the token of one call. Each call asks it, since a token
// ends.
type TokenSource func(context.Context) (secret.Text, error)

// Fixed gives always the same token.
func Fixed(token string) TokenSource {
	hidden := secret.Hide(token)
	return func(context.Context) (secret.Text, error) { return hidden, nil }
}

// New makes a client that sends its calls through h.
func New(tokens TokenSource, h *http.Client) *Client { return &Client{tokens: tokens, http: h} }

// Repository is written as owner/name.
type Repository string

// call sends one request to the address that the route is once it has its
// names, and reads the answer into receive, unless that is nil. A refusal comes
// as a StatusError that nothing wraps.
func (c *Client) call(ctx context.Context, method, route string, names *strings.Replacer, send, receive any) error {
	ctx, stop := context.WithTimeout(ctx, limit)
	defer stop()
	failed := func(err error) error {
		if ended := ctx.Err(); ended != nil {
			err = ended // an answer that this cuts may only seem to be a bad one
		} else if whole, ok := errors.AsType[*url.Error](err); ok {
			err = whole.Err // the rest of it is the address
		}
		return fmt.Errorf("%s %s: %w", method, route, err)
	}

	var body io.Reader
	if send != nil {
		encoded, err := json.Marshal(send)
		if err != nil {
			return failed(err)
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, api+names.Replace(route), body)
	if err != nil {
		return failed(err)
	}
	token, err := c.tokens(ctx)
	if err != nil {
		return failed(fmt.Errorf("the token: %w", err))
	}
	request.Header.Set("Authorization", "Bearer "+token.Reveal())
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", version)

	asks := *c.http
	asks.Transport = inside{cmp.Or(asks.Transport, http.DefaultTransport)}
	answer, err := asks.Do(request)
	if err != nil {
		return failed(err)
	}
	defer answer.Body.Close()
	if answer.StatusCode < 200 || answer.StatusCode > 299 {
		wait, err := until(answer)
		if err != nil {
			return failed(fmt.Errorf("GitHub answered %d, and why cannot be read: %w", answer.StatusCode, err))
		}
		return &StatusError{Method: method, Route: route, Status: answer.StatusCode,
			Until: wait, Needs: answer.Header.Get("X-Accepted-GitHub-Permissions")}
	}
	if receive == nil {
		return nil
	}
	// GitHub tells far more than is asked here, so any other field is taken.
	if err := json.NewDecoder(io.LimitReader(answer.Body, most)).Decode(receive); err != nil {
		return failed(fmt.Errorf("the answer cannot be read: %w", err))
	}
	return nil
}

// inside lets a call follow GitHub to another address of its API, as it does when a repository
// changed its name, and to nowhere else. net/http writes an address that it cannot read or reach
// in its error, with the name that it has. Without one, that answer is a refusal like any other.
type inside struct{ http.RoundTripper }

func (i inside) RoundTrip(r *http.Request) (*http.Response, error) {
	answer, err := i.RoundTripper.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if to, err := r.URL.Parse(answer.Header.Get("Location")); err != nil || to.Scheme != "https" || to.Host != host {
		answer.Header.Del("Location")
	}
	return answer, nil
}
