// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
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
		"a long one":  {says(http.StatusOK, message(usualType, 5, `[]`+strings.Repeat(" ", refusalLimit))), Update{ID: 3, Assigned: 5, Counted: true}},
		"no job left": {says(http.StatusOK, message(usualType, 0, `[]`)), Update{ID: 3, Counted: true}},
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

// TestAMessageThatNobodyCanReadKeepsItsId, by which it is handled, or it would stay before every
// other one, and its number when it came. With no id nobody can tell GitHub to forget it, and one
// that was cut on its way is asked for again, so both are errors.
func TestAMessageThatNobodyCanReadKeepsItsId(t *testing.T) {
	const number = `"statistics":{"totalAssignedJobs":5}`
	long, whole := "[]"+strings.Repeat(" ", answerLimit), Update{ID: 3, Assigned: 5, Counted: true}
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		want   Update
		kind   error
	}{
		"another type":        {says(http.StatusOK, message("News", 5, `[]`)), whole, ErrMalformed},
		"a bad entry":         {says(http.StatusOK, message(usualType, 5, `[{"messageType":"JobStarted","jobId":7}]`)), whole, ErrMalformed},
		"a bad number":        {says(http.StatusOK, `{"statistics":{"totalAssignedJobs":"5"},"messageId":3}`), Update{ID: 3}, ErrMalformed},
		"a number below zero": {says(http.StatusOK, message("News", -5, `[]`)), Update{ID: 3}, ErrMalformed},
		"a bad end":           {says(http.StatusOK, `{"messageId":3,`+number+`,"body":`), whole, ErrMalformed},
		"a mark before it, and names in another case": {says(http.StatusOK, "\xef\xbb\xbf"+`{"MessageID":3,"Statistics":{"TotalAssignedJobs":5}}`), whole, ErrMalformed},
		"one that is too long":                        {says(http.StatusOK, message(usualType, 5, long)), whole, ErrMalformed},
		"no id":                                       {says(http.StatusOK, `{"messageType":"`+usualType+`"}`), Update{}, ErrMalformed},
		"a part of its id":                            {says(http.StatusOK, `{"messageType":"News","messageId":3`), Update{}, ErrMalformed},
		"one that was cut":                            {cut(http.StatusOK, `{"messageId":3,"messageType":"News",`), Update{}, ErrNoAnswer},
		"a refusal":                                   {says(http.StatusBadRequest, message("News", 5, `[]`)), Update{}, ErrFailed},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := polled(t, 1, answers{poll: tc.answer})
			unread := got.Unread
			got.Unread = nil
			if !reflect.DeepEqual(got, tc.want) || !errors.Is(errors.Join(unread, err), tc.kind) || (err == nil) != (got.ID != 0) {
				t.Errorf("the poll brought %+v, unread for %v: %v; want %+v and “%v”", got, unread, err, tc.want, tc.kind)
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
	for room, want := range map[int][]int64{-1: nil, 2: {11, 12}, 5: {11, 12, 13}} {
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

// TestARefusedOfferCostsNoMessage: its number counts, and one that is never handled would stay
// before every other.
func TestARefusedOfferCostsNoMessage(t *testing.T) {
	got, err := polled(t, 1, answers{poll: says(http.StatusOK, message(usualType, 5, offers)), takeJobs: says(http.StatusForbidden, "")})
	if err != nil || got.ID != 3 || got.Assigned != 5 || !errors.Is(got.AcquireError, ErrRefused) {
		t.Errorf("the poll brought %+v: %v; want the message 3 with its 5 jobs, and the refusal told beside them", got, err)
	}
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
