// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// StatusError is an answer of GitHub that is no success.
type StatusError struct {
	Method string
	Route  string // the pattern of its address, such as /repos/{repository}
	Status int
	// Until is set when GitHub had too many requests: before it, it wants none.
	Until time.Time
	// Needs are the permissions that the call takes, as GitHub names them, such
	// as contents=read. It is empty when GitHub does not say.
	Needs string
}

func (e *StatusError) Error() string {
	said := fmt.Sprintf("%s %s: GitHub answered %d %s", e.Method, e.Route, e.Status, http.StatusText(e.Status))
	switch {
	case !e.Until.IsZero():
		said += ", and wants no request before " + e.Until.UTC().Format(time.RFC3339)
	case e.Needs != "":
		said += "; the call needs " + e.Needs
	}
	return said
}

// Answered says whether GitHub gave this status to the call itself. The call
// that makes its token may be refused as well, and that says nothing of what
// was asked.
func Answered(err error, status int) bool {
	refusal, ok := err.(*StatusError) //nolint:errorlint // one that is wrapped came from the call that makes the token
	return ok && refusal.Status == status
}

// until gives the time that GitHub names when it refuses a request because
// there were too many, and none for any other answer. Its order is that of
// https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api,
// where the words of the answer alone tell some of these refusals from others.
// When those cannot be read it is an error, or a limit would pass for a
// permission that is missing.
func until(answer *http.Response) (time.Time, error) {
	if answer.StatusCode != http.StatusForbidden && answer.StatusCode != http.StatusTooManyRequests {
		return time.Time{}, nil
	}
	if seconds, err := strconv.Atoi(answer.Header.Get("Retry-After")); err == nil {
		return time.Now().Add(time.Duration(seconds) * time.Second), nil
	}
	spent := answer.Header.Get("X-RateLimit-Remaining") == "0"
	if reset, err := strconv.ParseInt(answer.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil && spent {
		return time.Unix(reset, 0), nil
	}
	if !spent && answer.StatusCode == http.StatusForbidden {
		words, err := io.ReadAll(io.LimitReader(answer.Body, most))
		if err != nil || !bytes.Contains(words, []byte("secondary rate limit")) {
			return time.Time{}, err
		}
	}
	return time.Now().Add(time.Minute), nil
}
