// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// TestAnAnswerIsRefusedPastItsSize: the client keeps the whole of an answer in
// the memory. What is one byte too long here would serve but for that byte.
func TestAnAnswerIsRefusedPastItsSize(t *testing.T) {
	const group = `{"count":1,"value":[{"id":1}]}`
	const start, end = `{"message":"`, `","typeName":"JobStillRunningException"}`
	for name, tc := range map[string]struct {
		use, request string
		status       int
		body         func(more int) string
		fits, past   error
	}{
		"an answer": {"RunnerGroupID", findGroup, http.StatusOK,
			func(more int) string { return strings.Repeat(" ", answerLimit+more-len(group)) + group }, nil, ErrMalformed},
		"a refusal": {"RemoveRunner", dropRunner, http.StatusBadRequest,
			func(more int) string { return start + strings.Repeat("a", refusalLimit+more-len(start+end)) + end }, ErrJobStillRunning, ErrFailed},
	} {
		t.Run(name, func(t *testing.T) {
			for more, want := range map[int]error{0: tc.fits, 1: tc.past} {
				err := failure(t, tc.use, map[string]http.HandlerFunc{tc.request: says(tc.status, tc.body(more))})
				if !errors.Is(err, want) {
					t.Errorf("%d bytes too long: %.200v; want “%v”", more, err, want)
				}
			}
		})
	}
}

// TestACredentialThatEndsDuringARenewalIsRefused: the session is not what was
// lost, and another one would be refused too.
func TestACredentialThatEndsDuringARenewalIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// The token of the service serves for an hour, and the client asks for
		// another a minute before its end.
		client := clientOf(t, map[string]http.HandlerFunc{
			takeJobs: says(http.StatusUnauthorized, ""),
			renew: func(w http.ResponseWriter, r *http.Request) {
				<-time.After(20 * time.Second)
				says(http.StatusOK, openSession)(w, r)
			},
			registering: inTurn(says(http.StatusCreated, `{"token":"registration"}`), says(http.StatusUnauthorized, "")),
		})
		session, err := client.OpenSession(t.Context(), 7, "owner")
		if err != nil {
			t.Fatal(err)
		}
		<-time.After(58*time.Minute + 50*time.Second)
		if m, err := session.Receive(t.Context()); err != nil || !errors.Is(m.AcquireError, ErrRefused) {
			t.Errorf("the message is %+v: %v; want its offers refused for the credential", m, err)
		}
	})
}

// TestEachStepOfTheExchangeIsKnown: a credential goes through all of them, and
// that of an App through one more than a token.
func TestEachStepOfTheExchangeIsKnown(t *testing.T) {
	for _, address := range []string{
		"/app/installations/12/access_tokens",
		"/api/v3/repos/acme/app/actions/runners/registration-token",
		"/api/v3/actions/runner-registration",
	} {
		if got := placeOf(address); got != exchange {
			t.Errorf("%s is the place %d; want the exchange of a credential", address, got)
		}
	}
}

func TestAPauseIsReadInBothForms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for asked, want := range map[string]time.Duration{
			"": 0, "0": 0, "7": 7 * time.Second, "-7": 0, "soon": 0, "99999999999999999999": 0,
			time.Now().Add(time.Hour).UTC().Format(http.TimeFormat):  time.Hour,
			time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat): 0,
		} {
			if got := pauseOf(asked); got != want {
				t.Errorf("%q is a pause of %s; want %s", asked, got, want)
			}
		}
	})
}
