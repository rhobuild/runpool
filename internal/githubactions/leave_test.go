// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// TestASetIsLeftAtZero: the last number that GitHub hears of a scale set is zero, and then
// the session is closed, whatever became of that number. What fails for a moment is asked
// again, and nothing that came meanwhile is acknowledged. All of it has an end, also when
// nothing is answered.
func TestASetIsLeftAtZero(t *testing.T) {
	const second = time.Second
	refused := says(http.StatusForbidden, "")
	once, twice := []string{"announce 0", "close"}, []string{"announce 0", "announce 0", "close"}
	for name, tc := range map[string]struct {
		poll, close http.HandlerFunc
		want        error
		took        time.Duration
		asked       []string
	}{
		"nothing to tell":     {silent, usual(closeIt), nil, 2 * second, once},
		"a message":           {usual(poll), usual(closeIt), nil, 0, once},
		"a failure at first":  {inTurn(says(http.StatusBadGateway, ""), silent), usual(closeIt), nil, 2 * second, twice},
		"a refusal":           {refused, usual(closeIt), ErrRefused, 0, once},
		"a close that failed": {silent, refused, ErrRefused, 2 * second, once},
		"no answer at all":    {silent, silent, ErrNoAnswer, 10 * second, once},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var mu sync.Mutex
				var asked []string
				hears := func(what string, answer http.HandlerFunc) http.HandlerFunc {
					return func(w http.ResponseWriter, r *http.Request) {
						mu.Lock()
						asked = append(asked, what+r.Header.Get("X-ScaleSetMaxCapacity"))
						mu.Unlock()
						answer(w, r)
					}
				}
				session, err := clientOf(t, answers{poll: hears("announce ", tc.poll), closeIt: hears("close", tc.close),
					acknowledge: hears("forget", usual(acknowledge))}).OpenSession(t.Context(), 7, "owner")
				if err != nil {
					t.Fatal(err)
				}
				began := time.Now()
				err = session.Leave(t.Context())
				mu.Lock()
				defer mu.Unlock()
				if took := time.Since(began); !errors.Is(err, tc.want) || took != tc.took || !slices.Equal(asked, tc.asked) {
					t.Errorf("after %s GitHub was asked to %q: %v; want “%v” after %s, and it asked to %q", took, asked, err, tc.want, tc.took, tc.asked)
				}
			})
		})
	}
}

// TestAZeroIsTakenOnlyWhenItCameToGitHub: an answer that nobody can read says that it did, and
// so does a poll that is held. Whoever leaves a set is told of any other, by which GitHub goes
// on giving it jobs, though its session was closed.
func TestAZeroIsTakenOnlyWhenItCameToGitHub(t *testing.T) {
	expired := says(http.StatusUnauthorized, "")
	refusing := func(w http.ResponseWriter, r *http.Request) { // It never ends what it says.
		w.WriteHeader(http.StatusForbidden)
		w.(http.Flusher).Flush()
		silent(w, r)
	}
	for name, tc := range map[string]struct {
		changed answers
		want    error
	}{
		"held":                                   {answers{poll: silent}, nil},
		"held once it was asked again":           {answers{poll: inTurn(dies, silent)}, nil},
		"held once the token was renewed":        {answers{poll: inTurn(expired, silent)}, nil},
		"answered with no end":                   {answers{poll: endless}, nil},
		"answered with what nobody can read":     {answers{poll: says(http.StatusOK, `{"messageId":3,"messageType":"Other","body":"[]"}`)}, nil},
		"cut":                                    {answers{poll: dies}, ErrNoAnswer},
		"failed":                                 {answers{poll: says(http.StatusBadGateway, "")}, ErrFailed},
		"of a session that serves no more":       {answers{poll: expired}, ErrSessionLost},
		"of a token whose renewal has no answer": {answers{poll: expired, renew: silent}, ErrNoAnswer},
		"refused with no end":                    {answers{poll: refusing}, ErrRefused},
		"of an address that nobody can read":     {answers{open: says(http.StatusOK, strings.Replace(openSession, "http:", ":", 1))}, ErrMalformed},
		"of a renewal with no address":           {answers{poll: expired, renew: says(http.StatusOK, strings.Replace(openSession, "messageQueueUrl", "other", 1))}, ErrSessionLost},
		"of a renewal that nobody can read":      {answers{poll: expired, renew: says(http.StatusOK, "null")}, ErrMalformed},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var closed atomic.Int32
				tc.changed[closeIt] = counted(&closed, usual(closeIt))
				err := useOf(t, "Leave")(t.Context(), clientOf(t, tc.changed))
				if !errors.Is(err, tc.want) || closed.Load() != 1 {
					t.Errorf("Leave gave %v, and the session was closed %d times; want “%v”, and once", err, closed.Load(), tc.want)
				}
			})
		})
	}
}

// unreached carries no poll: its connection is still being made when the time is over.
type unreached struct{ http.RoundTripper }

func (u unreached) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("X-ScaleSetMaxCapacity") == "" {
		return u.RoundTripper.RoundTrip(r)
	}
	<-r.Context().Done()
	return nil, r.Context().Err()
}

// TestAZeroThatWasNotSentIsTold, though it took as long as one that is held.
func TestAZeroThatWasNotSentIsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := clientOf(t, nil)
		client.http.Transport = observed{unreached{client.http.Transport.(observed).next}}
		if err := useOf(t, "Leave")(t.Context(), client); !errors.Is(err, ErrNoAnswer) {
			t.Errorf("Leave gave %v; want “%v”", err, ErrNoAnswer)
		}
	})
}

// TestAZeroThatWentOutByADeadConnectionIsTold: net/http sends it again by itself, and here no
// other connection is made in time.
func TestAZeroThatWentOutByADeadConnectionIsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := clientOf(t, answers{poll: inTurn(usual(poll), dies)})
		by := client.http.Transport.(observed).next.(unsealed).Transport
		by.DisableKeepAlives = false
		session, err := client.OpenSession(t.Context(), 7, "owner")
		if err == nil {
			_, err = session.Poll(t.Context(), 1)
		}
		if err != nil {
			t.Fatal(err)
		}
		dial := by.DialContext
		var dials atomic.Int32
		by.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			if dials.Add(1) == 1 {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return dial(ctx, network, address)
		}
		if err := session.Leave(t.Context()); !errors.Is(err, ErrNoAnswer) || dials.Load() == 0 {
			t.Errorf("Leave gave %v after %d connections; want “%v”, and one that is not made", err, dials.Load(), ErrNoAnswer)
		}
	})
}

// TestALeaveEndsWithItsCaller, who is told that it did not come to its end.
func TestALeaveEndsWithItsCaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		session, err := clientOf(t, answers{poll: silent}).OpenSession(t.Context(), 7, "owner")
		if err != nil {
			t.Fatal(err)
		}
		ctx, end := context.WithTimeout(t.Context(), time.Second)
		defer end()
		began := time.Now()
		if err := session.Leave(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(began) != time.Second {
			t.Errorf("after %s: %v; want the end of the context after 1s", time.Since(began), err)
		}
	})
}
