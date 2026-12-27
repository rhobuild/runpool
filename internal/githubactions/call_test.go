// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

type answers = map[string]http.HandlerFunc

// silent gives no answer, and endless one that does not end. Both last until the
// client leaves, which the server sees once it has read what was asked.
func silent(_ http.ResponseWriter, r *http.Request) {
	if _, err := io.Copy(io.Discard, r.Body); err == nil {
		<-r.Context().Done()
	}
}

func endless(w http.ResponseWriter, r *http.Request) {
	each := time.NewTicker(time.Second)
	defer each.Stop()
	for {
		if _, err := w.Write([]byte(" ")); err != nil {
			return
		}
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			return
		case <-each.C:
		}
	}
}

// counted tells how many requests an answer was given to.
func counted(count *atomic.Int32, answer http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		answer(w, r)
	}
}

// usual is the answer to a request when all goes well, those of the exchange of the
// credential among them.
func usual(request string) http.HandlerFunc {
	if answer, ok := whenAllGoesWell[request]; ok {
		return answer
	}
	return authenticating(nil).ServeHTTP
}

// TestACallEndsInItsTime: what GitHub was asked before took no time here, so all of
// it is that of the last request.
func TestACallEndsInItsTime(t *testing.T) {
	for _, u := range uses {
		limit, said := 30*time.Second, "it took more than 30s"
		switch u.name {
		case "Poll":
			limit, said = 90*time.Second, "it took more than 1m30s"
		case "Receive":
			limit, said = 140*time.Second, "it took more than 2m20s"
		case "Leave":
			limit, said = 8*time.Second, "it took more than 8s"
		}
		for name, answer := range map[string]http.HandlerFunc{"no answer": silent, "an answer with no end": endless} {
			t.Run(u.name+", "+name, func(t *testing.T) {
				took, err := lasting(t, u.name, answers{u.request: answer})
				if e := asOurs(t, err); took != limit || !errors.Is(e, ErrNoAnswer) || e.Words != said {
					t.Errorf("after %s: %v; want “%v” after %s, and why", took, err, ErrNoAnswer, limit)
				}
			})
		}
	}
}

func TestTheLimitOfTheCallerIsItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, begun := clientOf(t, answers{dropRunner: silent}), time.Now()
		ctx, end := context.WithTimeout(t.Context(), 10*time.Second)
		defer end()
		if err := client.RemoveRunner(ctx, 5); !errors.Is(err, context.DeadlineExceeded) || time.Since(begun) != 10*time.Second {
			t.Errorf("after %s: %v; want the end of the context after 10s", time.Since(begun), err)
		}
	})
}

// TestACallThatWaitsForAnotherEndsInItsTime: the client asks for one token at a time,
// so a call may end with no request of its own, or with none after a refusal.
func TestACallThatWaitsForAnotherEndsInItsTime(t *testing.T) {
	for name, last := range map[string]*answer{"nothing was asked": nil, "a token had ended": {status: http.StatusUnauthorized}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, err := ask(t.Context(), "wait", repeating, func(ctx context.Context) (int, error) {
					ctx.Value(callKey{}).(*call).last = last
					<-ctx.Done()
					return 0, ctx.Err()
				})
				if want := "wait: no answer came: it took more than 30s"; asOurs(t, err).Error() != want {
					t.Errorf("error = %q; want %q", err, want)
				}
			})
		})
	}
}

// TestACallEndsThoughTheClientDoesNot: the lock behind which it waits for a token looks at no
// context, and whoever has it may have much longer. What the call had and what becomes of it
// is told to nobody, and ends nothing.
func TestACallEndsThoughTheClientDoesNot(t *testing.T) {
	for name, tc := range map[string]struct {
		caller time.Duration
		took   time.Duration
		want   string
	}{
		"its limit":  {time.Hour, 9 * time.Second, "wait: no answer came: it took more than 8s"},
		"its caller": {time.Second, 2 * time.Second, "wait: context deadline exceeded"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, end := context.WithTimeout(t.Context(), tc.caller)
				defer end()
				begun := time.Now()
				got, err := ask(ctx, "wait", closing, func(ctx context.Context) (int, error) {
					ctx.Value(callKey{}).(*call).last = &answer{status: http.StatusBadGateway, broken: io.ErrUnexpectedEOF}
					<-time.After(time.Minute)
					panic(panics)
				})
				if took := time.Since(begun); took != tc.took || got != 0 || err == nil || err.Error() != tc.want {
					t.Errorf("after %s: %d, %v; want %q after %s", took, got, err, tc.want, tc.took)
				}
				<-time.After(time.Minute)
			})
		})
	}
}

// TestAnAnswerThatComesAsItsCallerEndsIsKept: it may be a message, which GitHub gives once.
func TestAnAnswerThatComesAsItsCallerEndsIsKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, end := context.WithTimeout(t.Context(), time.Second)
		defer end()
		got, err := ask(ctx, "wait", repeating, func(ctx context.Context) (int, error) {
			<-ctx.Done()
			return 7, nil
		})
		if got != 7 || err != nil {
			t.Errorf("the call gave %d, %v; want 7", got, err)
		}
	})
}

// TestALimitIsToldAtOnce when its pause does not fit in the call, and always when it
// is on the exchange of the credential by a 403, which the client would ask again
// before the time that GitHub gave.
func TestALimitIsToldAtOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		request string
		status  int
	}{
		"a long one":      {dropRunner, http.StatusTooManyRequests},
		"of the exchange": {connecting, http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			took, err := lasting(t, "RemoveRunner", answers{tc.request: says(tc.status, "", "Retry-After", "60")})
			if e := asOurs(t, err); took != 0 || !errors.Is(e, ErrLimited) || e.RetryAfter != time.Minute {
				t.Errorf("after %s: %v, with a pause of %s; want “%v” at once, with one of 1m", took, err, e.RetryAfter, ErrLimited)
			}
		})
	}
}

// TestWhatFailsForAMomentIsAskedAgain, but for what may have been done all the same
// and would be done twice. An answer that is cut half way is asked for again in a
// poll alone, so only what is sent once has that case.
func TestWhatFailsForAMomentIsAskedAgain(t *testing.T) {
	once := map[string]bool{"EnsureScaleSet, of a new one": true, "MakeSet": true, "NewRunner": true, "OpenSession": true, "Poll, with an offer": true, "Poll": true}
	for _, u := range uses {
		for name, tc := range map[string]struct {
			answer http.HandlerFunc
			kind   error
		}{
			"a failure":     {says(http.StatusBadGateway, ""), ErrFailed},
			"no answer":     {dies, ErrNoAnswer},
			"a short limit": {says(http.StatusTooManyRequests, "", "Retry-After", "1"), ErrLimited},
			"a cut answer":  {cut(http.StatusOK, `{"id":7`), ErrNoAnswer},
		} {
			if name == "a cut answer" && !once[u.name] {
				continue
			}
			t.Run(u.name+", "+name, func(t *testing.T) {
				var asked atomic.Int32
				took, err := lasting(t, u.name, answers{u.request: counted(&asked, inTurn(tc.answer, usual(u.request)))})
				switch {
				case !once[u.name] && (err != nil || asked.Load() != 2):
					t.Errorf("asked %d times: %v; want it asked again, and no error", asked.Load(), err)
				case once[u.name] && (!errors.Is(err, tc.kind) || asked.Load() != 1 || took != 0):
					t.Errorf("asked %d times in %s: %v; want it asked once, and “%v” at once", asked.Load(), took, err, tc.kind)
				}
			})
		}
	}
}

// TestACallThatCreatesRepeatsTheRest: the token of the service and the renewal of a
// session create nothing that stays, and what was refused for a token was not done.
func TestACallThatCreatesRepeatsTheRest(t *testing.T) {
	refused, failed := says(http.StatusUnauthorized, ""), says(http.StatusBadGateway, "")
	for name, tc := range map[string]struct {
		use, request string
		changed      answers
		times        int32
	}{
		"the exchange of the credential": {"NewRunner", connecting, answers{connecting: inTurn(refused, failed, usual(connecting))}, 3},
		"a renewal": {"Poll, with an offer", takeJobs,
			answers{takeJobs: inTurn(refused, usual(takeJobs)), renew: inTurn(failed, usual(renew))}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			var asked atomic.Int32
			tc.changed[tc.request] = counted(&asked, tc.changed[tc.request])
			if err := failure(t, tc.use, tc.changed); err != nil || asked.Load() != tc.times {
				t.Errorf("asked %d times: %v; want %d, and no error", asked.Load(), err, tc.times)
			}
		})
	}
}

// TestARunnerIsAskedForByItsNameAndFolder: both are words, so one could take the place
// of the other.
func TestARunnerIsAskedForByItsNameAndFolder(t *testing.T) {
	for _, use := range []string{"GenerateJITConfig", "NewRunner"} {
		var asked struct{ Name, WorkFolder string }
		err := failure(t, use, answers{makeRunner: func(w http.ResponseWriter, r *http.Request) {
			if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
				t.Errorf("%s: %v", use, err)
			}
			usual(makeRunner)(w, r)
		}})
		if err != nil || asked.Name != "runner" || asked.WorkFolder != "_work" {
			t.Errorf("%s asked for %+v: %v; want the name runner and the folder _work", use, asked, err)
		}
	}
}

// TestARunnerIsFoundByItsName, and one that is not there is no error.
func TestARunnerIsFoundByItsName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := clientOf(t, answers{findRunner: func(w http.ResponseWriter, r *http.Request) {
			if r.FormValue("agentName") == "runner" {
				usual(findRunner)(w, r)
				return
			}
			says(http.StatusOK, `{"count":0,"value":[]}`)(w, r)
		}})
		for name, want := range map[string]int{"runner": 5, "another": 0} {
			if id, found, err := client.RunnerNamed(t.Context(), name); err != nil || id != want || found != (want != 0) {
				t.Errorf("%s: %d, %t, %v; want %d", name, id, found, err, want)
			}
		}
	})
}

// TestABadAnswerEndsNothing: an answer that lacks what it is for is told as one, and the
// program goes on to ask by the same client. The error names the request, by which
// GitHub finds it.
func TestABadAnswerEndsNothing(t *testing.T) {
	const none = `{"count":1,"value":[]}`
	for name, tc := range map[string]struct {
		use, request string
		status       int
		body         string
	}{
		"a group":  {"RunnerGroupID", findGroup, http.StatusOK, none},
		"a set":    {"ScaleSetByName", findSet, http.StatusOK, none},
		"a token":  {"RunnerGroupID", registering, http.StatusCreated, "null"},
		"a runner": {"NewRunner", makeRunner, http.StatusOK, "null"},
		"a number": {"RunnerNamed", findRunner, http.StatusOK, `{"count":1,"value":[{"name":"runner"}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client := clientOf(t, answers{tc.request: inTurn(says(tc.status, tc.body, "X-GitHub-Request-Id", "E1B2:3F4A:5"), usual(tc.request))})
				ask := useOf(t, tc.use)
				e := asOurs(t, ask(t.Context(), client))
				if !errors.Is(e, ErrMalformed) || e.Status != tc.status || e.Request != "E1B2:3F4A:5" || e.Op == "" {
					t.Errorf("error = %v, of the request %q; want “%v”, on the answer of %d to E1B2:3F4A:5", e, e.Request, ErrMalformed, tc.status)
				}
				if err := ask(t.Context(), client); err != nil {
					t.Errorf("the call after it: %v", err)
				}
			})
		})
	}
}

// breaking is a transport that panics, at once or when its answer is read.
type breaking struct{ answers bool }

const panics = "nothing at http://example.com/" + marked

func (b breaking) RoundTrip(*http.Request) (*http.Response, error) {
	if !b.answers {
		panic(panics)
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"X-Github-Request-Id": {"E1B2:3F4A:5"}}, Body: b}, nil
}

func (breaking) Read([]byte) (int, error) { panic(panics) }
func (breaking) Close() error             { return nil }

// TestAPanicIsAnError, whatever makes it. Like any other it tells no address, and names
// the request when there was an answer.
func TestAPanicIsAnError(t *testing.T) {
	for name, tc := range map[string]struct {
		answers bool
		status  int
		request string
	}{
		"with no answer": {false, 0, ""},
		"in an answer":   {true, http.StatusOK, "E1B2:3F4A:5"},
	} {
		t.Run(name, func(t *testing.T) {
			client, err := NewClient(ClientConfig{ConfigURL: "https://example.com/acme/app",
				Credential: credential.Secret{Token: secret.Hide("t0ken")}, Transport: breaking{tc.answers}})
			if err != nil {
				t.Fatal(err)
			}
			e := asOurs(t, client.RemoveRunner(t.Context(), 5))
			if !errors.Is(e, ErrBroken) || !strings.HasSuffix(e.Error(), ": nothing at [address]") {
				t.Errorf("error = %v; want “%v” and what it says, with no address", e, ErrBroken)
			}
			if e.Status != tc.status || e.Request != tc.request {
				t.Errorf("an answer of %d to %q; want one of %d to %q", e.Status, e.Request, tc.status, tc.request)
			}
		})
	}
}
