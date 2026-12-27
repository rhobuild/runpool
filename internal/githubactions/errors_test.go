// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// refusal is one in the form of the Actions service.
func refusal(status int, exception string) http.HandlerFunc {
	return says(status, `{"message":"words of the day","typeName":"GitHub.Actions.Runtime.WebApi.`+exception+`, GitHub.Actions.Runtime.WebApi"}`)
}

// asOurs gives the Error that an error is, when nothing of the client is in it.
func asOurs(t *testing.T, err error) *Error {
	t.Helper()
	e, ok := errors.AsType[*Error](err)
	if !ok || reflect.TypeOf(err) != reflect.TypeFor[*Error]() {
		t.Fatalf("error = %#v; want one of ours", err)
	}
	kind := errors.Unwrap(e)
	if fmt.Sprintf("%T", kind) != "*errors.errorString" || errors.Is(kind, scaleset.ErrInvalidGitHubConfigURL) {
		t.Fatalf("%v is of the kind %#v; want one of ours", err, kind)
	}
	return e
}

func TestEachRefusalIsOneOfOurs(t *testing.T) {
	refused := says(http.StatusUnauthorized, "")
	for name, tc := range map[string]struct {
		use     string
		changed answers
		kind    error
		status  int
		pause   time.Duration
	}{
		"no answer":                        {"RemoveRunner", answers{dropRunner: dies}, ErrNoAnswer, 0, 0},
		"an answer that is cut":            {"RunnerGroupID", answers{findGroup: cut(http.StatusOK, `{"count":1`)}, ErrNoAnswer, 0, 0},
		"a refusal that is cut":            {"RemoveRunner", answers{dropRunner: cut(http.StatusForbidden, "no")}, ErrRefused, http.StatusForbidden, 0},
		"a limit":                          {"Receive", answers{poll: says(http.StatusTooManyRequests, "", "Retry-After", "60")}, ErrLimited, http.StatusTooManyRequests, time.Minute},
		"a limit by a 403":                 {"RemoveRunner", answers{dropRunner: says(http.StatusForbidden, "", "Retry-After", "30")}, ErrLimited, http.StatusForbidden, 30 * time.Second},
		"a limit by the hour":              {"RemoveRunner", answers{dropRunner: spent(time.Hour)}, ErrLimited, http.StatusForbidden, time.Hour},
		"a runner of that name":            {"GenerateJITConfig", answers{makeRunner: refusal(http.StatusConflict, "AgentExistsException")}, ErrRunnerExists, http.StatusConflict, 0},
		"no such runner":                   {"RemoveRunner", answers{dropRunner: refusal(http.StatusNotFound, "AgentNotFoundException")}, ErrRunnerNotFound, http.StatusNotFound, 0},
		"a runner with a job":              {"RemoveRunner", answers{dropRunner: refusal(http.StatusBadRequest, "JobStillRunningException")}, ErrJobStillRunning, http.StatusBadRequest, 0},
		"that name, by its whole name":     {"GenerateJITConfig", answers{makeRunner: refusal(http.StatusConflict, "TaskAgentExistsException")}, ErrRunnerExists, http.StatusConflict, 0},
		"no runner, by its whole name":     {"RemoveRunner", answers{dropRunner: refusal(http.StatusNotFound, "TaskAgentNotFoundException")}, ErrRunnerNotFound, http.StatusNotFound, 0},
		"a job, by its whole name":         {"RemoveRunner", answers{dropRunner: refusal(http.StatusBadRequest, "TaskAgentJobStillRunningException")}, ErrJobStillRunning, http.StatusBadRequest, 0},
		"a set of that name":               {"EnsureScaleSet, of a new one", answers{createSet: refusal(http.StatusBadRequest, "RunnerScaleSetExistsException")}, ErrSetExists, http.StatusBadRequest, 0},
		"a name in other capitals":         {"RemoveRunner", answers{dropRunner: says(http.StatusBadRequest, `{"TypeName":"JobStillRunningException"}`)}, ErrJobStillRunning, http.StatusBadRequest, 0},
		"another session":                  {"OpenSession", answers{open: says(http.StatusConflict, "")}, ErrSessionConflict, http.StatusConflict, 0},
		"another conflict":                 {"DeleteScaleSet", answers{deleteSet: says(http.StatusConflict, "")}, ErrFailed, http.StatusConflict, 0},
		"a session that expired":           {"Close", answers{closeIt: refusal(http.StatusBadRequest, "RunnerScaleSetSessionExpiredException")}, ErrSessionLost, http.StatusBadRequest, 0},
		"a session that is gone":           {"Close", answers{closeIt: says(http.StatusNotFound, "")}, ErrSessionLost, http.StatusNotFound, 0},
		"a renewal that does not serve":    {"Receive", answers{poll: refused}, ErrSessionLost, http.StatusUnauthorized, 0},
		"nor for an offer":                 {"Receive, with an offer", answers{takeJobs: refused}, ErrSessionLost, http.StatusUnauthorized, 0},
		"a renewal that is refused":        {"Receive", answers{poll: refused, renew: refused}, ErrRefused, http.StatusUnauthorized, 0},
		"a renewal that comes too late":    {"Receive", answers{poll: refused, renew: says(http.StatusNotFound, "")}, ErrSessionLost, http.StatusNotFound, 0},
		"a session for a set that is gone": {"OpenSession", answers{open: says(http.StatusNotFound, "")}, ErrNotFound, http.StatusNotFound, 0},
		"a limit once the token is lost":   {"Poll", answers{poll: inTurn(refused, says(http.StatusTooManyRequests, "", "Retry-After", "30")), renew: sessionWith(t, "messageQueueAccessToken", nil)}, ErrSessionLost, http.StatusTooManyRequests, 30 * time.Second},
		"a limit on closing what is bad":   {"OpenSession", answers{open: sessionWith(t, "statistics", nil), closeIt: says(http.StatusTooManyRequests, "", "Retry-After", "60")}, ErrMalformed, http.StatusOK, time.Minute},
		"no such group":                    {"RunnerGroupID", answers{findGroup: says(http.StatusOK, `{"count":0,"value":[]}`)}, ErrNoGroup, http.StatusOK, 0},
		"no such group, after a mark":      {"RunnerGroupID", answers{findGroup: says(http.StatusOK, "\xef\xbb\xbf"+`{"count":0,"value":[]}`)}, ErrNoGroup, http.StatusOK, 0},
		"no such group, in other capitals": {"RunnerGroupID", answers{findGroup: says(http.StatusOK, `{"Count":0,"Value":[]}`)}, ErrNoGroup, http.StatusOK, 0},
		"two groups of a name":             {"RunnerGroupID", answers{findGroup: says(http.StatusOK, `{"count":2,"value":[{},{}]}`)}, ErrMalformed, http.StatusOK, 0},
		"no such set":                      {"DeleteScaleSet", answers{deleteSet: refusal(http.StatusNotFound, "RunnerScaleSetNotFoundException")}, ErrNotFound, http.StatusNotFound, 0},
		"a credential":                     {"RunnerGroupID, with a token to get", answers{registering: says(http.StatusUnauthorized, `{"message":"Bad credentials"}`)}, ErrRefused, http.StatusUnauthorized, 0},
		"a credential for something else":  {"RunnerGroupID, with a token to get", answers{registering: says(http.StatusForbidden, "")}, ErrRefused, http.StatusForbidden, 0},
		"an answer that is no JSON":        {"ScaleSetByName", answers{findSet: says(http.StatusOK, "<html>")}, ErrMalformed, http.StatusOK, 0},
		"an address that is none":          {"Receive", answers{open: says(http.StatusOK, strings.Replace(openSession, ".com/", ".com:x/", 1))}, ErrMalformed, 0, 0},
		"a runner with no credential":      {"GenerateJITConfig", answers{makeRunner: says(http.StatusOK, `{"runner":{"id":5}}`)}, ErrMalformed, http.StatusOK, 0},
		"a credential with no runner":      {"GenerateJITConfig", answers{makeRunner: says(http.StatusOK, `{"encodedJITConfig":"a"}`)}, ErrMalformed, http.StatusOK, 0},
		"a runner with no id":              {"NewRunner", answers{makeRunner: says(http.StatusOK, `{"runner":{"name":"runner"},"encodedJITConfig":"a"}`)}, ErrMalformed, http.StatusOK, 0},
		"a group with no id":               {"RunnerGroupID", answers{findGroup: says(http.StatusOK, `{"count":1,"value":[{}]}`)}, ErrMalformed, http.StatusOK, 0},
		"a set with no id":                 {"ScaleSetByName", answers{findSet: says(http.StatusOK, `{"count":1,"value":[{}]}`)}, ErrMalformed, http.StatusOK, 0},
		"a new set with no id":             {"EnsureScaleSet, of a new one", answers{createSet: says(http.StatusOK, `{"RunnerSetting":{"disableUpdate":true}}`)}, ErrMalformed, http.StatusOK, 0},
		"a changed set with no id":         {"EnsureScaleSet, of an old one", answers{updateSet: says(http.StatusOK, `{"RunnerSetting":{"disableUpdate":true}}`)}, ErrMalformed, http.StatusOK, 0},
		"a request that is wrong":          {"OpenSession", answers{open: says(http.StatusBadRequest, "")}, ErrFailed, http.StatusBadRequest, 0},
		"a failure of GitHub":              {"Acknowledge", answers{acknowledge: says(http.StatusBadGateway, "")}, ErrFailed, http.StatusBadGateway, 0},
		"a failure that says until when":   {"DeleteScaleSet", answers{deleteSet: says(http.StatusServiceUnavailable, "", "Retry-After", "7")}, ErrFailed, http.StatusServiceUnavailable, 7 * time.Second},
		"an answer after one that failed":  {"RemoveRunner", answers{dropRunner: inTurn(says(http.StatusBadGateway, ""), refusal(http.StatusNotFound, "AgentNotFoundException"))}, ErrRunnerNotFound, http.StatusNotFound, 0},
		"no answer after one that came":    {"RemoveRunner", answers{dropRunner: inTurn(says(http.StatusBadGateway, ""), dies)}, ErrNoAnswer, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			e := asOurs(t, failure(t, tc.use, tc.changed))
			if !errors.Is(e, tc.kind) || e.Status != tc.status || e.RetryAfter != tc.pause {
				t.Errorf("%v: status %d, a pause of %s; want “%v”, %d and %s", e, e.Status, e.RetryAfter, tc.kind, tc.status, tc.pause)
			}
		})
	}
}

func TestAnErrorSaysWhatFailed(t *testing.T) {
	for want, err := range map[string]error{
		`open a session: another session has the scale set: 409 Conflict, RunnerScaleSetSessionConflictException: words of the day`: failure(t, "OpenSession",
			map[string]http.HandlerFunc{open: refusal(http.StatusConflict, "RunnerScaleSetSessionConflictException")}),
		`find runner group "default": the credential is refused: 401 Unauthorized: Bad credentials`: failure(t, "RunnerGroupID, with a token to get",
			map[string]http.HandlerFunc{registering: says(http.StatusUnauthorized, `{"message":"Bad credentials","status":"401"}`)}),
		`remove runner 5: no answer came: EOF`: failure(t, "RemoveRunner", map[string]http.HandlerFunc{dropRunner: dies}),
		`register runner "runner": the answer is not usable: 200 OK: it has no runner, or no credential for it`: failure(t, "GenerateJITConfig",
			map[string]http.HandlerFunc{makeRunner: says(http.StatusOK, `{}`)}),
		`open a session: the answer is not usable: 200 OK: it has no token; close it: it failed: 400 Bad Request`: failure(t, "OpenSession",
			map[string]http.HandlerFunc{open: sessionWith(t, "messageQueueAccessToken", nil), closeIt: says(http.StatusBadRequest, "")}),
		`find runner group "default": the answer is not usable: 200 OK: it is too long`: failure(t, "RunnerGroupID",
			map[string]http.HandlerFunc{findGroup: says(http.StatusOK, strings.Repeat(" ", answerLimit+1))}),
	} {
		if err.Error() != want {
			t.Errorf("error = %q\nwant    %q", err, want)
		}
	}
}

// spent is a limit that has nothing left until an hour, which has no Retry-After.
func spent(until time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		says(http.StatusForbidden, "", "X-RateLimit-Remaining", "0", "X-RateLimit-Reset", fmt.Sprint(time.Now().Add(until).Unix()))(w, r)
	}
}

// inTurn gives each answer once, and the last one from then on.
func inTurn(answers ...http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		answer := answers[0]
		answers = answers[min(1, len(answers)-1):]
		answer(w, r)
	}
}

// broken is each way in which a request may fail. The words of the refusal have the
// address that was asked, as those of a proxy do.
var broken = map[string]http.HandlerFunc{
	"a refusal": func(w http.ResponseWriter, r *http.Request) {
		says(http.StatusBadGateway, "<p>We could not open http://"+r.Host+r.URL.String()+" today</p>")(w, r)
	},
	"no answer":             dies,
	"an answer that is cut": cut(http.StatusOK, `{"encodedJITConfig":"`+marked+`"`),
	"a bad answer":          says(http.StatusOK, marked),
}

func eachFailure(t *testing.T, look func(*testing.T, error)) {
	for _, u := range uses {
		for name, answer := range broken {
			t.Run(u.name+", "+name, func(t *testing.T) {
				look(t, failure(t, u.name, map[string]http.HandlerFunc{u.request: answer}))
			})
		}
	}
}

func TestNoErrorOfTheClientLeaves(t *testing.T) {
	eachFailure(t, func(t *testing.T, err error) {
		if e := asOurs(t, err); e.Op == "" {
			t.Errorf("%v does not say what was tried", err)
		}
	})
	for target, want := range map[string]string{
		"https://github.com/acme/app": "make a client for https://github.com/acme/app: the credential is refused: invalid credentials: ",
		"https://github.com/a/b/c":    "make a client: it failed: the address of the target: it has to be https://<host>/<owner>",
		"https://github.com:x/a":      "make a client: it failed: the address of the target: it cannot be read as a URL",
	} {
		_, err := NewClient(ClientConfig{ConfigURL: target})
		if e := asOurs(t, err); e.Status != 0 || !strings.HasPrefix(e.Error(), want) {
			t.Errorf("%s with no credential: %v; want “%s”", target, err, want)
		}
	}
}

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
	eachFailure(t, holdsNone)
	holdsNone(t, failure(t, "RemoveRunner", map[string]http.HandlerFunc{
		dropRunner: says(http.StatusBadRequest, `{"typeName":"/a?`+marked+`"}`, "ActivityId", "http://example.com/"+marked)}))
	for _, address := range []string{"http://example.com:x", "http://", "ftp://example.com"} {
		holdsNone(t, failure(t, "Receive", map[string]http.HandlerFunc{
			open: says(http.StatusOK, strings.Replace(openSession, "http://example.com", address, 1))}))
	}
	for _, target := range []string{"https://github.com/a/b?of=" + marked, "https://user:" + marked + "@github.com/a/b", "https://github.com:x/" + marked} {
		_, err := NewClient(ClientConfig{ConfigURL: target})
		holdsNone(t, err)
	}
}

// TestTheSameFailureHasTheSameWords: the text goes to the store each time that it
// changes, so what is new in each call is not in it. The log has the id of the call.
func TestTheSameFailureHasTheSameWords(t *testing.T) {
	limited := func(id, hour string) error {
		return failure(t, "RemoveRunner", map[string]http.HandlerFunc{dropRunner: says(http.StatusForbidden,
			`{"message":"You have exceeded a secondary rate limit. Please include the request ID `+id+` and timestamp 2026-12-25 `+hour+` UTC."}`,
			"X-GitHub-Request-Id", id)})
	}
	first, second := asOurs(t, limited("E1B2:3F4A:5", "10:11:12")), asOurs(t, limited("E1B2:3F4A:6", "10:11:17"))
	if first.Error() != second.Error() || !strings.Contains(first.Words, "a secondary rate limit") {
		t.Errorf("the same limit is told as\n%s\n%s", first, second)
	}
	if !errors.Is(first, ErrLimited) || first.Request != "E1B2:3F4A:5" || second.Request != "E1B2:3F4A:6" {
		t.Errorf("the calls are %q and %q of “%v”; want the id of each, and a limit", first.Request, second.Request, errors.Unwrap(first))
	}
	var logged bytes.Buffer
	slog.New(slog.NewTextHandler(&logged, nil)).Error("a call failed", "error", first)
	if !strings.Contains(logged.String(), `(request E1B2:3F4A:5)"`) {
		t.Errorf("the log says %s; want the id of the call too", logged.String())
	}
	service := asOurs(t, failure(t, "RemoveRunner", map[string]http.HandlerFunc{dropRunner: says(http.StatusNotFound, "", "ActivityId", "8a7b")}))
	if service.Request != "8a7b" {
		t.Errorf("the call is %q; want the id that the Actions service gives", service.Request)
	}
}

// TestAnOutageIsReportedInALine: the error of a provider that is down goes
// to the log and to the status report of each binding, so it carries the
// status and not the page that came with it.
func TestAnOutageIsReportedInALine(t *testing.T) {
	page := "<title>Unicorn!</title>\n" + strings.Repeat("<p>We are having a problem.</p>\n", 1000)
	for _, u := range uses {
		err := failure(t, u.name, map[string]http.HandlerFunc{u.request: says(http.StatusServiceUnavailable, page, "Content-Type", "text/html")})
		if !strings.Contains(err.Error(), ": 503 Service Unavailable: <title>Unicorn!</title> <p>We are") {
			t.Errorf("%s: error = %q; want the status and the start of the page, in a line", u.name, err)
		}
		if e := asOurs(t, err); len(e.Words) > wordsLimit || len(e.Error()) > wordsLimit+150 {
			t.Errorf("%s: the error has %d bytes: it carries the page", u.name, len(e.Error()))
		}
	}
	both := asOurs(t, failure(t, "OpenSession", answers{open: sessionWith(t, "messageQueueUrl", nil), closeIt: says(http.StatusBadRequest, page)}))
	if len(both.Words) > wordsLimit {
		t.Errorf("a refused session and its close: the words have %d bytes: they carry the page", len(both.Words))
	}
}

// TestALongRefusalStaysReadable: which refusal it is comes in the JSON of
// the answer, and a cut one would be read as any other failure.
func TestALongRefusalStaysReadable(t *testing.T) {
	err := failure(t, "RemoveRunner", map[string]http.HandlerFunc{dropRunner: says(http.StatusBadRequest,
		`{"message":"`+strings.Repeat("busy ", 10000)+`","typeName":"JobStillRunningException"}`)})
	if !errors.Is(err, ErrJobStillRunning) || !strings.Contains(err.Error(), "400 Bad Request, JobStillRunningException: busy busy") {
		t.Errorf("error = %.200q; want the runner told as busy, by the name and the words of GitHub", err)
	}
}

func TestWordsSayWhatLasts(t *testing.T) {
	refused := &net.OpError{Op: "read", Net: "tcp", Source: &net.TCPAddr{IP: net.IPv6loopback, Port: 51234},
		Addr: &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 443}, Err: syscall.ECONNRESET}
	for name, tc := range map[string]struct{ text, want string }{
		"the port of this computer": {refused.Error(), "read tcp 192.0.2.1:443: " + syscall.ECONNRESET.Error()},
		"an hour":                   {"has expired: current time 2026-12-25T10:11:12Z is after 2026-12-24T00:00:00Z", "has expired: current time is after"},
		"an address":                {`GET "https://a:b@a.test/c?d=e&f=g": no`, `GET "[address]": no`},
		"the end of an address":     {"GET /b?c=d HTTP/1.1 is refused", "GET [address] HTTP/1.1 is refused"},
		"an escaped address":        {"next=https%3a%2F%2Fa.test%2Fb is no page", "[address] is no page"},
		"the end of an escaped one": {"/b%3fc%3Dd is no page", "[address] is no page"},
		"an address in JSON":        {`{"error":"no https:\/\/a.test\/b today"}`, `{"error":"no [address] today"}`},
		"an address in HTML":        {"no https:&#x2F;&#x2F;a.test&#x2F;b today", "no [address] today"},
		"a request of HTTP/2":       {"stream error: stream ID 37; INTERNAL_ERROR; received from peer", "stream error: INTERNAL_ERROR; received from peer"},
		"the last one of HTTP/2":    {"closed the connection; LastStreamID=199, ErrCode=NO_ERROR", "closed the connection; ErrCode=NO_ERROR"},
		"a question":                {"Is it there? No", "Is it there? No"},
		"what is no letter":         {"\ta\x1b[31m\r\nb\u202ec\x00", "a [31m b c"},
		"what is no text":           {"a\xff\xfeb", "ab"},
		"a letter at the limit":     {strings.Repeat("a", wordsLimit-1) + "ñ", strings.Repeat("a", wordsLimit-1)},
	} {
		if got := words(tc.text, ""); got != tc.want || !utf8.ValidString(got) {
			t.Errorf("%s: %q; want %q", name, got, tc.want)
		}
	}
}

// TestACallThatIsStoppedGivesTheErrorOfItsContext, which says what was tried.
func TestACallThatIsStoppedGivesTheErrorOfItsContext(t *testing.T) {
	client, err := NewClient(ClientConfig{ConfigURL: "https://github.com/acme/app", Credential: credential.Secret{Token: secret.Hide("t0ken")}, Transport: &given{}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := client.RemoveRunner(ctx, 5); !errors.Is(err, ctx.Err()) || !strings.Contains(err.Error(), "remove runner 5") {
		t.Errorf("error = %v; want the end of the context, and what it ended", err)
	}
}
