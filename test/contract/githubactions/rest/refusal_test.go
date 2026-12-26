// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// served sends each request to a handler, in the goroutine that asks.
func served(h http.HandlerFunc) network {
	return func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		h(w, r)
		return w.Result(), nil
	}
}

// GitHub refuses with the same status a call that comes too soon, which may be
// asked again, and one that is not allowed, which may not. The time of the test
// begins with the year 2000.
func TestARefusalTellsWhatItIsFor(t *testing.T) {
	const words = `{"message":"You have exceeded a secondary rate limit. Please wait a few minutes before you try again."}`
	const soon = "GET /repos/{repository}/actions/runs/{run}: GitHub answered 403 Forbidden, and wants no request before 2000-01-01T00:"
	for name, test := range map[string]struct {
		status  int
		headers map[string]string
		body    string
		wait    time.Duration
		said    string
	}{
		"it names the seconds": {
			status: http.StatusForbidden, headers: map[string]string{"Retry-After": "40", "X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "946685400", "X-Accepted-GitHub-Permissions": "actions=read"},
			wait: 40 * time.Second, said: soon + "00:40Z",
		},
		"nothing is left of the hour": {
			status: http.StatusForbidden, headers: map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "946685400"},
			wait: 10 * time.Minute, said: soon + "10:00Z",
		},
		"nothing is left, and it names no end": {
			status: http.StatusForbidden, headers: map[string]string{"X-RateLimit-Remaining": "0"},
			wait: time.Minute, said: soon + "01:00Z",
		},
		"it says so in words alone": {
			status: http.StatusForbidden, headers: map[string]string{"X-RateLimit-Remaining": "4000", "X-RateLimit-Reset": "946685400"}, body: words,
			wait: time.Minute, said: soon + "01:00Z",
		},
		"its status says so": {
			status: http.StatusTooManyRequests, wait: time.Minute,
			said: "GET /repos/{repository}/actions/runs/{run}: GitHub answered 429 Too Many Requests, and wants no request before 2000-01-01T00:01:00Z",
		},
		"a permission is missing": {
			status: http.StatusForbidden, headers: map[string]string{"X-Accepted-GitHub-Permissions": "actions=read", "X-RateLimit-Remaining": "4000", "X-RateLimit-Reset": "946685400"},
			body: `{"message":"Resource not accessible by integration"}`,
			said: "GET /repos/{repository}/actions/runs/{run}: GitHub answered 403 Forbidden; the call needs actions=read",
		},
		"it is not there, with nothing left of the hour": {
			status: http.StatusNotFound, headers: map[string]string{"X-Accepted-GitHub-Permissions": "actions=read", "X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "946685400"},
			said: "GET /repos/{repository}/actions/runs/{run}: GitHub answered 404 Not Found; the call needs actions=read",
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := through(served(func(w http.ResponseWriter, _ *http.Request) {
					for header, value := range test.headers {
						w.Header().Set(header, value)
					}
					w.WriteHeader(test.status)
					fmt.Fprint(w, test.body)
				}))
				_, err := c.Run(t.Context(), repository, run)
				refusal, ok := errors.AsType[*rest.StatusError](err)
				if !ok || refusal.Status != test.status || refusal.Needs != test.headers["X-Accepted-GitHub-Permissions"] {
					t.Fatalf("it came as %#v", err)
				}
				var wait time.Duration
				if !refusal.Until.IsZero() {
					wait = time.Until(refusal.Until)
				}
				if wait != test.wait {
					t.Errorf("it asks to wait %s; want %s", wait, test.wait)
				}
				if err.Error() != test.said {
					t.Errorf("it says %q; want %q", err, test.said)
				}
			})
		})
	}
}

// A refusal whose words are cut may be of either kind.
func TestARefusalThatIsCutTellsNeither(t *testing.T) {
	c := through(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(body(func([]byte) (int, error) {
			return 0, io.ErrUnexpectedEOF
		}))}, nil
	})
	_, err := c.Run(t.Context(), repository, run)
	if _, told := errors.AsType[*rest.StatusError](err); told || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("a 403 that was cut gave %v", err)
	}
}
