// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// usualType is the one type of message that the client reads.
const usualType = "RunnerScaleSetJobMessages"

// message is one of GitHub: what the scale set is told, with the entries as a text.
func message(of string, assigned int, entries string) string {
	return `{"messageId":3,"messageType":"` + of + `","statistics":{"totalAssignedJobs":` + strconv.Itoa(assigned) +
		`,"totalIdleRunners":9},"body":` + strconv.Quote(entries) + `}`
}

// polled gives what one poll brings, of a session that hears the given answers.
func polled(t *testing.T, room int, changed answers) (u Update, err error) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		session, failed := clientOf(t, changed).OpenSession(t.Context(), 7, "owner")
		if failed != nil {
			t.Fatal(failed)
		}
		u, err = session.Poll(t.Context(), room)
	})
	return u, err
}

func TestAPollGivesNumbersAndRows(t *testing.T) {
	const job = `"jobId":"a","ownerName":"acme","repositoryName":"app","jobWorkflowRef":"acme/app/.github/workflows/ci.yml@refs/heads/main",
		"jobDisplayName":"build","eventName":"push","workflowRunId":12,"requestLabels":["linux","large"],"queueTime":"2026-12-26T10:00:01Z",
		"scaleSetAssignTime":"2026-12-26T10:00:02Z","runnerAssignTime":"2026-12-26T10:00:03Z","finishTime":"2026-12-26T10:00:04Z","runnerName":"runner-1"`
	second := func(n int) time.Time { return time.Date(2026, 12, 26, 10, 0, n, 0, time.UTC) }
	row := Job{ID: "a", Owner: "acme", Repository: "app", Workflow: "acme/app/.github/workflows/ci.yml@refs/heads/main", Name: "build",
		Event: "push", Run: 12, Labels: []string{"linux", "large"}, Runner: "runner-1",
		Queued: second(1), Assigned: second(2), Taken: second(3), Finished: second(4)}
	ended := row
	ended.Result = "succeeded"
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		want   Update
	}{
		"a job that began and one that ended": {
			says(http.StatusOK, message(usualType, 5, `[{"messageType":"JobStarted",`+job+`},{"messageType":"JobCompleted","result":"succeeded",`+job+`}]`)),
			Update{ID: 3, Assigned: 5, Counted: true, Started: []Job{row}, Completed: []Job{ended}}},
		"no job left": {says(http.StatusOK, message(usualType, 0, `[]`)), Update{ID: 3, Counted: true}},
		"no number":   {says(http.StatusOK, `{"messageId":3,"messageType":"`+usualType+`","body":""}`), Update{ID: 3}},
		"no number among the others": {
			says(http.StatusOK, `{"messageId":3,"messageType":"`+usualType+`","statistics":{"totalIdleRunners":9}}`), Update{ID: 3}},
		"nothing": {says(http.StatusAccepted, ""), Update{}},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := polled(t, 1, answers{poll: tc.answer}); err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("the poll brought\n%+v: %v; want\n%+v", got, err, tc.want)
			}
		})
	}
}

// long is a content that no answer may have.
var long = strings.Repeat("a", answerLimit)

// TestAMessageThatNobodyCanReadKeepsItsId, by which it is handled, and its number when it
// came.
func TestAMessageThatNobodyCanReadKeepsItsId(t *testing.T) {
	const unread = "wait for a message: the answer is not usable: 200 OK: "
	const bad = unread + "its content cannot be read, and its type is " + usualType
	for name, tc := range map[string]struct {
		body string
		want Update
		why  string
	}{
		"another type":        {message("News", 5, `[]`), Update{ID: 3, Assigned: 5, Counted: true}, unread + "its content cannot be read, and its type is News"},
		"a bad entry":         {message(usualType, 5, `[{"messageType":"JobStarted","jobId":7}]`), Update{ID: 3, Assigned: 5, Counted: true}, bad},
		"no list of entries":  {message(usualType, 5, `<html>`), Update{ID: 3, Assigned: 5, Counted: true}, bad},
		"an unknown entry":    {message(usualType, 5, `[{"messageType":"JobPaused"}]`), Update{ID: 3, Assigned: 5, Counted: true}, ""},
		"a bad number":        {`{"statistics":{"totalAssignedJobs":"5"},"messageType":"` + usualType + `","messageId":3}`, Update{ID: 3}, bad},
		"a number in another": {`{"statistics":7,"messageType":"` + usualType + `","messageId":3}`, Update{ID: 3}, bad},
		"a bad end":           {`{"messageId":3,"messageType":"` + usualType + `","statistics":{"totalAssignedJobs":5},"body":`, Update{ID: 3, Assigned: 5, Counted: true}, bad},
		"after a mark":        {"\xef\xbb\xbf" + message("News", 5, `[]`), Update{ID: 3, Assigned: 5, Counted: true}, unread + "its content cannot be read, and its type is News"},
		"words that are none": {`{"a":"` + "\xff" + `",` + message("News", 5, `[]`)[1:], Update{ID: 3, Assigned: 5, Counted: true}, unread + "its content cannot be read, and its type is News"},
		"a name twice":        {`{"a":1,"a":2,` + message("News", 5, `[]`)[1:], Update{ID: 3, Assigned: 5, Counted: true}, unread + "its content cannot be read, and its type is News"},
		"too long":            {message(usualType, 5, long), Update{ID: 3, Assigned: 5, Counted: true}, unread + "it is too long"},
		"too long, with the number after it": {`{"messageId":3,"body":"` + long + `","statistics":{"totalAssignedJobs":5}}`,
			Update{ID: 3}, unread + "it is too long"},
		"no type": {`{"messageId":3}`, Update{ID: 3}, unread + "its content cannot be read, and it has no type"},
		"a number that is bad the second time": {`{"messageId":3,"statistics":{"totalAssignedJobs":5},"statistics":7,"messageType":"News"}`,
			Update{ID: 3}, unread + "its content cannot be read, and its type is News"},
		"a number below zero": {message("News", -5, `[]`), Update{ID: 3}, unread + "its content cannot be read, and its type is News"},
		"names in another case": {`{"MessageID":3,"messagetype":"News","Statistics":{"TotalAssignedJobs":5}}`,
			Update{ID: 3, Assigned: 5, Counted: true}, unread + "its content cannot be read, and its type is News"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := polled(t, 1, answers{poll: says(http.StatusOK, tc.body)})
			why := ""
			if got.Unread != nil {
				why = asOurs(t, got.Unread).Error()
			}
			got.Unread = nil
			if err != nil || !reflect.DeepEqual(got, tc.want) || why != tc.why {
				t.Errorf("the poll brought %+v, unread for %q: %v; want %+v and %q", got, why, err, tc.want, tc.why)
			}
		})
	}
}

// TestAMessageWithNoIdIsAnError, since nobody can tell GitHub to forget it. One that was
// cut on its way is asked for again, and is no message that cannot be read.
func TestAMessageWithNoIdIsAnError(t *testing.T) {
	const unknown = "its content cannot be read, and it has no id"
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		kind   error
		words  string
	}{
		"no id":                {says(http.StatusOK, `{"messageType":"`+usualType+`"}`), ErrMalformed, "it has no id"},
		"an id of zero":        {says(http.StatusOK, `{"messageId":0,"messageType":"News"}`), ErrMalformed, unknown},
		"an id that is none":   {says(http.StatusOK, `{"messageId":"3","messageType":"`+usualType+`"}`), ErrMalformed, unknown},
		"no message":           {says(http.StatusOK, "null"), ErrMalformed, unknown},
		"a page":               {says(http.StatusOK, "<html>"), ErrMalformed, unknown},
		"too long, and its id": {says(http.StatusOK, `{"body":"`+long+`","messageId":3}`), ErrMalformed, "it is too long"},
		"a part of its id":     {says(http.StatusOK, `{"messageType":"News","messageId":3`), ErrMalformed, unknown},
		"a cut one":            {cut(http.StatusOK, `{"messageId":3,"messageType":"News",`), ErrNoAnswer, "unexpected EOF"},
		"a refusal":            {says(http.StatusBadRequest, message("News", 5, `[]`)), ErrFailed, message("News", 5, `[]`)},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := polled(t, 1, answers{poll: tc.answer})
			if e := asOurs(t, err); !errors.Is(e, tc.kind) || e.Words != tc.words || !reflect.DeepEqual(got, Update{}) {
				t.Errorf("the poll brought %+v: %v; want nothing, and “%v: %s”", got, e, tc.kind, tc.words)
			}
		})
	}
}

// TestAMessageThatBreaksTheClientKeepsItsId: a panic is told like any other content that
// cannot be read.
func TestAMessageThatBreaksTheClientKeepsItsId(t *testing.T) {
	_, err := ask(t.Context(), "wait", polling, func(ctx context.Context) (int, error) {
		read := &answer{place: queue, status: http.StatusOK}
		read.body.WriteString(message(usualType, 5, `[]`))
		ctx.Value(callKey{}).(*call).last = read
		panic("a content")
	})
	if e := asOurs(t, err); !errors.Is(e, ErrBroken) || e.message.ID != 3 || e.message.Assigned != 5 {
		t.Errorf("%v, of the message %+v; want “%v”, of the message 3", e, e.message, ErrBroken)
	}
}

// offers are three jobs that GitHub offers in one message.
const offers = `[{"messageType":"JobAvailable","jobId":"a","runnerRequestId":11},{"messageType":"JobAvailable","jobId":"b","runnerRequestId":12},
	{"messageType":"JobAvailable","jobId":"c","runnerRequestId":13}]`

func TestOffersAreTakenUpToTheRoom(t *testing.T) {
	for room, want := range map[int][]int64{-1: nil, 0: nil, 2: {11, 12}, 5: {11, 12, 13}} {
		var announced string
		var taken []int64
		got, err := polled(t, room, answers{
			poll: func(w http.ResponseWriter, r *http.Request) {
				announced = r.Header.Get("X-ScaleSetMaxCapacity")
				says(http.StatusOK, message(usualType, 5, offers))(w, r)
			},
			takeJobs: func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&taken); err != nil {
					t.Error(err)
				}
				says(http.StatusOK, `{"count":0,"value":[]}`)(w, r)
			},
		})
		if err != nil || got.AcquireError != nil || announced != strconv.Itoa(max(room, 0)) || !slices.Equal(taken, want) {
			t.Errorf("with room for %d, %s was announced and %v were asked for: %v, %v; want %v", room, announced, taken, err, got.AcquireError, want)
		}
	}
}

// TestAPollThatEndsWithItsOffersKeepsItsMessage: the number of a message that was read
// serves, whatever becomes of its offers.
func TestAPollThatEndsWithItsOffersKeepsItsMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		session, err := clientOf(t, answers{poll: says(http.StatusOK, message(usualType, 5, offers)), takeJobs: silent}).OpenSession(t.Context(), 7, "owner")
		if err != nil {
			t.Fatal(err)
		}
		ctx, end := context.WithTimeout(t.Context(), 10*time.Second)
		defer end()
		got, err := session.Poll(ctx, 3)
		if err != nil || got.ID != 3 || got.Assigned != 5 || !errors.Is(got.AcquireError, context.DeadlineExceeded) {
			t.Errorf("the poll brought %+v: %v; want the message 3 with its 5 jobs, and its offers ended with the context", got, err)
		}
	})
}

// TestAMessageIsNotAskedForAgain once it was handled, also when GitHub refuses to forget
// it. Nothing else says whether it was: what comes after it is what the next poll asks.
func TestAMessageIsNotAskedForAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var after, forgotten []string
		session, err := clientOf(t, answers{
			poll: func(w http.ResponseWriter, r *http.Request) {
				after = append(after, r.FormValue("lastMessageId"))
				says(http.StatusAccepted, "")(w, r)
			},
			acknowledge: func(w http.ResponseWriter, r *http.Request) {
				forgotten = append(forgotten, r.PathValue("message"))
				says(http.StatusForbidden, "")(w, r)
			},
		}).OpenSession(t.Context(), 7, "owner")
		if err != nil {
			t.Fatal(err)
		}
		_, before := session.Poll(t.Context(), 1)
		refused := asOurs(t, session.Handled(t.Context(), 3))
		_, then := session.Poll(t.Context(), 1)
		if before != nil || then != nil || !errors.Is(refused, ErrRefused) || !slices.Equal(after, []string{"", "3"}) || !slices.Equal(forgotten, []string{"3"}) {
			t.Errorf("the polls asked for what comes after %q (%v, %v), and GitHub was told to forget %q and said %v; want nothing and then 3, 3 to forget, and the refusal told",
				after, before, then, forgotten, refused)
		}
	})
}

// answering is a GitHub with no network, which gives one answer to each poll.
type answering struct{ message string }

func (a *answering) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	switch {
	case r.URL.Path == "/queue":
		says(http.StatusOK, a.message)(w, r)
	case strings.HasSuffix(r.URL.Path, "/acquirejobs"):
		says(http.StatusOK, `{"count":0,"value":[]}`)(w, r)
	default:
		authenticating(says(http.StatusOK, openSession)).ServeHTTP(w, r)
	}
	return w.Result(), nil
}

// FuzzAMessageOfGitHub: whatever comes, a poll gives a message with its id or an error,
// and the client does not break.
func FuzzAMessageOfGitHub(f *testing.F) {
	for _, seed := range []string{"", "null", "[]", `{"messageId":3}`, `{"messageId":-3,"messageType":"News"}`, message("News", 5, "[]"),
		message(usualType, 5, offers), message(usualType, 5, `[null]`), message(usualType, -5, `[{"messageType":"JobStarted","queueTime":""}]`)} {
		f.Add(seed)
	}
	github := &answering{}
	client, err := NewClient(ClientConfig{ConfigURL: "https://example.com/acme/app",
		Credential: credential.Secret{Token: secret.Hide("t0ken")}, Transport: github})
	if err != nil {
		f.Fatal(err)
	}
	session, err := client.OpenSession(f.Context(), 7, "owner")
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, body string) {
		github.message = body
		got, err := session.Poll(t.Context(), 2)
		if (err == nil) != (got.ID > 0) || errors.Is(err, ErrBroken) || errors.Is(got.Unread, ErrBroken) {
			t.Errorf("the poll brought %+v: %v; want a message with its id, or an error", got, err)
		}
	})
}
