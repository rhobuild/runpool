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

// sessionWithout is the answer of a session that lacks a field.
func sessionWithout(field string) http.HandlerFunc {
	return says(http.StatusOK, strings.Replace(openSession, `"`+field+`"`, `"other"`, 1))
}

// TestASessionThatLacksSomethingIsNotOpen, and it is closed, by its id, so that it
// does not keep the scale set from the next one.
func TestASessionThatLacksSomethingIsNotOpen(t *testing.T) {
	for field, times := range map[string]int32{"sessionId": 0, "messageQueueUrl": 1, "messageQueueAccessToken": 1, "statistics": 1} {
		var closed atomic.Int32
		_, err := failure(t, "OpenSession", answers{open: sessionWithout(field), closeIt: counted(&closed, usual(closeIt))})
		if !errors.Is(err, ErrMalformed) || closed.Load() != times {
			t.Errorf("with no %s: %v, and it was closed %d times; want “%v”, and %d", field, err, closed.Load(), ErrMalformed, times)
		}
	}
}

// TestASetIsLeftAtZero: the last number that GitHub hears of a scale set is zero, or it goes on
// giving it jobs, and then the session is closed, whatever became of that number. A poll that is
// held says that the zero came to GitHub, and so does an answer that nobody can read. Whoever
// leaves the set is told of any other. No message that comes meanwhile is acknowledged.
func TestASetIsLeftAtZero(t *testing.T) {
	const second = time.Second
	refused, expired := says(http.StatusForbidden, ""), says(http.StatusUnauthorized, "")
	once, twice := []string{"announce 0", "close"}, []string{"announce 0", "announce 0", "close"}
	for name, tc := range map[string]struct {
		poll, close http.HandlerFunc
		want        error
		took        time.Duration // at most
		asked       []string
	}{
		"held":                       {silent, usual(closeIt), nil, 2 * second, once},
		"held after a failure":       {inTurn(says(http.StatusBadGateway, ""), silent), usual(closeIt), nil, 2 * second, twice},
		"answered":                   {usual(poll), usual(closeIt), nil, 0, once},
		"answered with no end":       {endless, usual(closeIt), nil, 2 * second, once},
		"refused":                    {refused, usual(closeIt), ErrRefused, 0, once},
		"cut":                        {dies, usual(closeIt), ErrNoAnswer, 2 * second, twice},
		"of a session that is lost":  {expired, usual(closeIt), ErrSessionLost, 0, twice},
		"held, and the close failed": {silent, refused, ErrRefused, 2 * second, once},
		"no answer to either":        {silent, silent, ErrNoAnswer, 10 * second, once},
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
				if took := time.Since(began); !errors.Is(err, tc.want) || took > tc.took || !slices.Equal(asked, tc.asked) {
					t.Errorf("after %s GitHub was asked to %q: %v; want “%v” after %s at most, and it asked to %q", took, asked, err, tc.want, tc.took, tc.asked)
				}
			})
		})
	}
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
