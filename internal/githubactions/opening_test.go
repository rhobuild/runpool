// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

// sessionWith is the answer of a session with one field changed, or with none of
// that name when the value is nil.
func sessionWith(t *testing.T, field string, value any) http.HandlerFunc {
	t.Helper()
	var session map[string]any
	if err := json.Unmarshal([]byte(openSession), &session); err != nil {
		t.Fatal(err)
	}
	if _, has := session[field]; !has {
		t.Fatalf("a session has no field %q", field)
	}
	if session[field] = value; value == nil {
		delete(session, field)
	}
	body, err := json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	return says(http.StatusOK, string(body))
}

// TestASessionThatLacksSomethingIsNotOpen, and it is closed, by its id, so that it
// does not keep the scale set from the next one.
func TestASessionThatLacksSomethingIsNotOpen(t *testing.T) {
	for name, tc := range map[string]struct {
		opened http.HandlerFunc
		words  string // of any version of the client, or none when each has its own
		closed int32
	}{
		"id":         {sessionWith(t, "sessionId", nil), "it has no id", 0},
		"address":    {sessionWith(t, "messageQueueUrl", nil), "it has no address", 1},
		"token":      {sessionWith(t, "messageQueueAccessToken", nil), "it has no token", 1},
		"statistics": {sessionWith(t, "statistics", nil), "it has no statistics", 1},
		"everything": {says(http.StatusOK, "{}"), "it has no id", 0},
		"no session": {says(http.StatusOK, "null"), "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			var closed atomic.Int32
			e := asOurs(t, failure(t, "OpenSession", answers{open: tc.opened, closeIt: counted(&closed, usual(closeIt))}))
			if !errors.Is(e, ErrMalformed) || e.Status != http.StatusOK || tc.words != "" && e.Words != tc.words {
				t.Errorf("%v; want “%v”, and what it lacks", e, ErrMalformed)
			}
			if got := closed.Load(); got != tc.closed {
				t.Errorf("it was closed %d times; want %d", got, tc.closed)
			}
		})
	}
}

// TestARenewalChangesNoNumber: a session is renewed with no statistics, or with those
// of another moment.
func TestARenewalChangesNoNumber(t *testing.T) {
	jobs := func(n int) any { return map[string]int{"totalAssignedJobs": n} }
	for name, statistics := range map[string]any{"none": nil, "another": jobs(7)} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var renewals atomic.Int32
				client := clientOf(t, answers{
					open:  sessionWith(t, "statistics", jobs(3)),
					poll:  inTurn(says(http.StatusUnauthorized, ""), usual(poll)),
					renew: counted(&renewals, sessionWith(t, "statistics", statistics)),
				})
				session, err := client.OpenSession(t.Context(), 7, "owner")
				if err != nil {
					t.Fatal(err)
				}
				opened := session.Assigned()
				if u, err := session.Poll(t.Context(), 1); err != nil || u.ID == 0 || renewals.Load() != 1 {
					t.Fatalf("the message is %+v after %d renewals: %v; want one after one", u, renewals.Load(), err)
				}
				if now := session.Assigned(); opened != 3 || now != 3 {
					t.Errorf("%d jobs at the opening and %d after the renewal; want 3 in both", opened, now)
				}
			})
		})
	}
}

// TestARenewalWithNoAddressIsALostSession, and so is one with no token: whoever hears
// by the session opens another. What came of the request does not tell it, since that
// one went nowhere or was cut.
func TestARenewalWithNoAddressIsALostSession(t *testing.T) {
	for lack, field := range map[string]string{"address": "messageQueueUrl", "token": "messageQueueAccessToken"} {
		for use, request := range map[string]string{"Poll": poll, "Poll, with an offer": takeJobs, "Acknowledge": acknowledge, "Handled": acknowledge} {
			t.Run(lack+", "+use, func(t *testing.T) {
				e := asOurs(t, failure(t, use, answers{
					request: inTurn(says(http.StatusUnauthorized, ""), dies),
					renew:   sessionWith(t, field, nil),
				}))
				if !errors.Is(e, ErrSessionLost) || e.Words != "its renewal gave no "+lack {
					t.Errorf("%v; want “%v”, and what it lacks", e, ErrSessionLost)
				}
			})
		}
	}
}

// TestWhatGitHubGrantedOutlastsTheSession: jobs are asked for at the service and not at
// the address of the session, so they may be granted right after the renewal lost it.
func TestWhatGitHubGrantedOutlastsTheSession(t *testing.T) {
	if err := failure(t, "Poll, with an offer", answers{
		takeJobs: inTurn(says(http.StatusUnauthorized, ""), usual(takeJobs)),
		renew:    sessionWith(t, "messageQueueUrl", nil),
	}); err != nil {
		t.Errorf("%v; want the jobs that were granted", err)
	}
}
