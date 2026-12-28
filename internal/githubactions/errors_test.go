// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestEachRefusalIsOneOfOurs, by which its caller knows what to do. A limit whose pause does
// not fit in the call is told at once.
func TestEachRefusalIsOneOfOurs(t *testing.T) {
	const ok, hour = http.StatusOK, "946688400" // of the first hour of a bubble
	refused := says(http.StatusUnauthorized, "")
	for name, tc := range map[string]struct {
		use     string
		changed answers
		kind    error
		status  int
		pause   time.Duration
	}{
		"no answer":                       {"RemoveRunner", answers{dropRunner: dies}, ErrNoAnswer, 0, 0},
		"no answer after one that came":   {"RemoveRunner", answers{dropRunner: inTurn(says(http.StatusBadGateway, ""), dies)}, ErrNoAnswer, 0, 0},
		"an answer that is cut":           {"RunnerGroupID", answers{findGroup: cut(ok, `{"count":1`)}, ErrNoAnswer, 0, 0},
		"a refusal that is cut":           {"RemoveRunner", answers{dropRunner: cut(http.StatusForbidden, "no")}, ErrRefused, http.StatusForbidden, 0},
		"a failure of GitHub":             {"Acknowledge", answers{acknowledge: says(http.StatusBadGateway, "")}, ErrFailed, http.StatusBadGateway, 0},
		"a limit":                         {"RemoveRunner", answers{dropRunner: says(http.StatusTooManyRequests, "", "Retry-After", "60")}, ErrLimited, http.StatusTooManyRequests, time.Minute},
		"a limit until a date":            {"RemoveRunner", answers{dropRunner: says(http.StatusForbidden, "", "Retry-After", "Sat, 01 Jan 2000 01:00:00 GMT")}, ErrLimited, http.StatusForbidden, time.Hour},
		"a limit until the hour":          {"RemoveRunner", answers{dropRunner: spent}, ErrLimited, http.StatusForbidden, time.Hour},
		"a limit of the exchange":         {"RemoveRunner", answers{connecting: says(http.StatusForbidden, "", "Retry-After", "60")}, ErrLimited, http.StatusForbidden, time.Minute},
		"a runner of that name":           {"NewRunner", answers{makeRunner: refusal(http.StatusConflict, "TaskAgentExistsException")}, ErrRunnerExists, http.StatusConflict, 0},
		"no such runner":                  {"RemoveRunner", answers{dropRunner: refusal(http.StatusNotFound, "TaskAgentNotFoundException")}, ErrRunnerNotFound, http.StatusNotFound, 0},
		"a runner with a job":             {"RemoveRunner", answers{dropRunner: refusal(http.StatusBadRequest, "JobStillRunningException")}, ErrJobStillRunning, http.StatusBadRequest, 0},
		"a set of that name":              {"MakeSet", answers{createSet: refusal(http.StatusBadRequest, "RunnerScaleSetExistsException")}, ErrSetExists, http.StatusBadRequest, 0},
		"no such set":                     {"DeleteScaleSet", answers{deleteSet: refusal(http.StatusNotFound, "RunnerScaleSetNotFoundException")}, ErrNotFound, http.StatusNotFound, 0},
		"no such set to listen to":        {"OpenSession", answers{open: says(http.StatusNotFound, "")}, ErrNotFound, http.StatusNotFound, 0},
		"no such group":                   {"ScaleSetByName", answers{findGroup: says(ok, `{"count":0,"value":[]}`)}, ErrNoGroup, ok, 0},
		"another session":                 {"OpenSession", answers{open: says(http.StatusConflict, "")}, ErrSessionConflict, http.StatusConflict, 0},
		"another conflict":                {"DeleteScaleSet", answers{deleteSet: says(http.StatusConflict, "")}, ErrFailed, http.StatusConflict, 0},
		"a session that expired":          {"Close", answers{closeIt: refusal(http.StatusBadRequest, "RunnerScaleSetSessionExpiredException")}, ErrSessionLost, http.StatusBadRequest, 0},
		"a session that is gone":          {"Close", answers{closeIt: says(http.StatusNotFound, "")}, ErrSessionLost, http.StatusNotFound, 0},
		"a renewal that does not serve":   {"Receive", answers{poll: refused}, ErrSessionLost, http.StatusUnauthorized, 0},
		"a renewal that is refused":       {"Receive", answers{poll: refused, renew: refused}, ErrRefused, http.StatusUnauthorized, 0},
		"a renewal with no address":       {"Poll", answers{poll: refused, renew: sessionWithout("messageQueueUrl")}, ErrSessionLost, 0, 0},
		"a renewal with no token":         {"Poll", answers{poll: refused, renew: sessionWithout("messageQueueAccessToken")}, ErrSessionLost, http.StatusUnauthorized, 0},
		"a credential":                    {"RunnerGroupID, with a token to get", answers{registering: refused}, ErrRefused, http.StatusUnauthorized, 0},
		"an answer that is no JSON":       {"ScaleSetByName", answers{findSet: says(ok, "<html>")}, ErrMalformed, ok, 0},
		"an address that is none":         {"Receive", answers{open: says(ok, strings.Replace(openSession, ".com/", ".com:x/", 1))}, ErrMalformed, 0, 0},
		"a group that is counted alone":   {"RunnerGroupID", answers{findGroup: says(ok, `{"count":1,"value":[]}`)}, ErrMalformed, ok, 0},
		"a set with no id":                {"ScaleSetByName", answers{findSet: says(ok, `{"count":1,"value":[{}]}`)}, ErrMalformed, ok, 0},
		"nobody says that no set is":      {"SetNamed", answers{findSet: says(ok, `{}`)}, ErrMalformed, ok, 0},
		"a part of a list of sets":        {"SetsOf", answers{findSet: says(ok, `{"count":2,"value":[`+newSet+`]}`)}, ErrMalformed, ok, 0},
		"a runner that may have a job":    {"RunnersOf", answers{listRunners: says(ok, `{"total_count":1,"runners":[{"id":5,"name":"a","status":"online"}]}`)}, ErrMalformed, ok, 0},
		"a runner with no credential":     {"NewRunner", answers{makeRunner: says(ok, `{"runner":{"id":5}}`)}, ErrMalformed, ok, 0},
		"a limit of the REST API":         {"Address", answers{readAddress: says(http.StatusForbidden, "", "Retry-After", "90", "X-RateLimit-Remaining", "0", "X-RateLimit-Reset", hour)}, ErrLimited, http.StatusForbidden, 90 * time.Second},
		"one until the hour":              {"Address", answers{readAddress: spent}, ErrLimited, http.StatusForbidden, time.Hour},
		"one by its words":                {"Address", answers{readAddress: says(http.StatusForbidden, `{"message":"You have exceeded a secondary rate limit."}`, "X-RateLimit-Reset", hour)}, ErrLimited, http.StatusForbidden, 0},
		"one with no pause":               {"Address", answers{readAddress: says(http.StatusTooManyRequests, "")}, ErrLimited, http.StatusTooManyRequests, 0},
		"a refusal with calls left":       {"Address", answers{readAddress: says(http.StatusForbidden, "", "X-RateLimit-Remaining", "4999")}, ErrRefused, http.StatusForbidden, 0},
		"a repository that may be public": {"Address", answers{readAddress: says(ok, `{"id":31}`)}, ErrMalformed, ok, 0},
		"a group that says too little":    {"Groups", answers{listGroups: says(ok, `{"total_count":1,"runner_groups":[{"id":2,"name":"Second"}]}`)}, ErrMalformed, ok, 0},
	} {
		t.Run(name, func(t *testing.T) {
			took, err := failure(t, tc.use, tc.changed)
			e := asOurs(t, err)
			if !errors.Is(e, tc.kind) || e.Status != tc.status || e.RetryAfter != tc.pause {
				t.Errorf("%v: status %d, a pause of %s; want “%v”, %d and %s", e, e.Status, e.RetryAfter, tc.kind, tc.status, tc.pause)
			}
			if errors.Is(e, ErrLimited) && took != 0 {
				t.Errorf("%v: told after %s; want it at once", e, took)
			}
		})
	}
}

// TestAnErrorIsALineThatSaysWhatFailed: it goes to the log and to the state, so it has the status
// and the first words of GitHub, and not the page that came with them.
func TestAnErrorIsALineThatSaysWhatFailed(t *testing.T) {
	page := "<title>Unicorn!</title>\n" + strings.Repeat("<p>We are having a problem.</p>\n", 1000)
	_, err := failure(t, "RemoveRunner", answers{dropRunner: says(http.StatusServiceUnavailable, page)})
	if text := err.Error(); len(text) > 300 || !strings.HasPrefix(text, "remove runner 5: it failed: 503 Service Unavailable: <title>Unicorn!</title> <p>We are") {
		t.Errorf("error = %q; want what was tried, the status and the start of the page, in a line", text)
	}
}

// TestNoErrorNorLogTellsASecret, whichever call fails, however it does, and by whichever
// credential. The words of the refusal have the address that was asked, as those of a proxy do.
func TestNoErrorNorLogTellsASecret(t *testing.T) {
	var logged bytes.Buffer
	before, writer := slog.Default(), log.Writer()
	t.Cleanup(func() { slog.SetDefault(before); log.SetOutput(writer) })
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	holdsNone := func(t *testing.T, err error) {
		t.Helper()
		slog.Error("a call failed", "error", err)
		if told := fmt.Sprintf("%v, %+v, %s", err, *asOurs(t, err), logged.String()); strings.Contains(told, marked) || strings.Contains(told, "example.com") {
			t.Errorf("a credential or a URL is in %s", told)
		}
		logged.Reset()
	}
	token, app := credential.Secret{Token: secret.Hide(marked + "-credential")}, installed(t)
	fails := func(name string, used credential.Secret, u usage, changed answers) {
		t.Run(u.name+", "+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { holdsNone(t, u.ask(t.Context(), clientWith(t, used, changed))) })
		})
	}
	broken := answers{
		"a refusal": func(w http.ResponseWriter, r *http.Request) {
			says(http.StatusBadGateway, "<p>We could not open http://"+r.Host+r.URL.String()+" today</p>")(w, r)
		},
		"no answer":             dies,
		"an answer that is cut": cut(http.StatusOK, `{"encodedJITConfig":"`+marked+`"`),
		"a bad answer":          says(http.StatusOK, marked),
	}
	for name, answer := range broken {
		for _, u := range uses {
			fails(name, token, u, answers{u.request: answer})
			fails(name+", by an App", app, u, answers{u.request: answer})
		}
		fails(name+", for the token of an App", app, usage{name: "Address", ask: useOf(t, "Address")}, answers{exchangeToken: answer})
	}
	removes := usage{name: "RemoveRunner", ask: useOf(t, "RemoveRunner")}
	fails("in the name of a refusal", token, removes, answers{dropRunner: says(http.StatusBadRequest, `{"typeName":"/a?`+marked+`"}`, "ActivityId", "http://example.com/"+marked)})
	for _, address := range []string{"http://example.com:x", "http://", "ftp://example.com"} {
		fails("at "+address, token, usage{name: "Receive", ask: useOf(t, "Receive")},
			answers{open: says(http.StatusOK, strings.Replace(openSession, "http://example.com", address, 1))})
	}
	for _, target := range []string{"https://github.com/a/b?of=" + marked, "https://user:" + marked + "@github.com/a/b", "https://github.com:x/" + marked} {
		_, err := NewClient(ClientConfig{ConfigURL: target})
		holdsNone(t, err)
	}
}

// TestTheSameFailureHasTheSameWords: the text goes to the store each time that it
// changes, so what is new in each call is not in it. The log has the id of the call.
func TestTheSameFailureHasTheSameWords(t *testing.T) {
	limited := func(id, hour string) *Error {
		_, err := failure(t, "RemoveRunner", answers{dropRunner: says(http.StatusForbidden,
			`{"message":"You have exceeded a secondary rate limit. Please include the request ID `+id+` and timestamp 2026-12-25 `+hour+` UTC."}`,
			"X-GitHub-Request-Id", id)})
		return asOurs(t, err)
	}
	first, second := limited("E1B2:3F4A:5", "10:11:12"), limited("E1B2:3F4A:6", "10:11:17")
	if first.Error() != second.Error() || !strings.Contains(first.Words, "a secondary rate limit") {
		t.Errorf("the same limit is told as\n%s\n%s", first, second)
	}
	if logged := first.LogValue().String(); !strings.Contains(logged, "E1B2:3F4A:5") {
		t.Errorf("the log says %s; want the id of the call too", logged)
	}
}

// TestWordsHaveNoAddress in any of the forms in which a text may have one, nor what is new each
// time, nor a sign that moves the cursor of who reads them.
func TestWordsHaveNoAddress(t *testing.T) {
	for text, want := range map[string]string{
		`GET "https://a:b@a.test/c?d=e&f=g": no`:                    `GET "[address]": no`,
		"GET /b?c=d HTTP/1.1 is refused":                            "GET [address] HTTP/1.1 is refused",
		"next=https%3a%2F%2Fa.test%2Fb is none":                     "[address] is none",
		"/b%3fc%3Dd is no page":                                     "[address] is no page",
		`{"error":"no https:\/\/a.test\/b now"}`:                    `{"error":"no [address] now"}`,
		"no https:&#x2F;&#x2F;a.test&#x2F;b now":                    "no [address] now",
		"read tcp [::1]:51234->192.0.2.1:443: reset":                "read tcp 192.0.2.1:443: reset",
		"stream error: stream ID 37; INTERNAL_ERROR":                "stream error: INTERNAL_ERROR",
		"closed the connection; LastStreamID=199, ErrCode=NO_ERROR": "closed the connection; ErrCode=NO_ERROR",
		"\ta\x1b[31m\r\nb\u202ec\x00":                               "a [31m b c",
	} {
		if got := words(text, ""); got != want {
			t.Errorf("%q is told as %q; want %q", text, got, want)
		}
	}
}
