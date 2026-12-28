// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestACallEndsInItsTime: what GitHub was asked before took no time here, so all of
// it is that of the last request.
func TestACallEndsInItsTime(t *testing.T) {
	for use, tc := range map[string]struct {
		request string
		limit   time.Duration
	}{
		"RemoveRunner": {dropRunner, 30 * time.Second},
		"Poll":         {poll, 90 * time.Second},
		"Receive":      {poll, 140 * time.Second},
		"Leave":        {closeIt, 8 * time.Second},
	} {
		for name, answer := range map[string]http.HandlerFunc{"no answer": silent, "an answer with no end": endless} {
			t.Run(use+", "+name, func(t *testing.T) {
				took, err := failure(t, use, answers{tc.request: answer})
				if e := asOurs(t, err); took != tc.limit || !errors.Is(e, ErrNoAnswer) || !strings.Contains(e.Words, "it took more than ") {
					t.Errorf("after %s: %v; want “%v” after %s, and why", took, err, ErrNoAnswer, tc.limit)
				}
			})
		}
	}
}

// TestACallEndsWithItsCaller, also when the client below does not end: the lock behind which it
// waits for a token looks at no context. One that its caller leaves alone ends in its own time.
// What the client still writes then is read by nobody.
func TestACallEndsWithItsCaller(t *testing.T) {
	removes := func(ctx context.Context, c *Client) error { return c.RemoveRunner(ctx, 5) }
	waits := func(ctx context.Context, _ *Client) error {
		return tell(ctx, "wait", func(ctx context.Context) error {
			<-time.After(time.Minute)
			ctx.Value(callKey{}).(*call).last = &answer{}
			return nil
		})
	}
	for name, tc := range map[string]struct {
		ask  func(context.Context, *Client) error
		left time.Duration // until the caller ends it
		took time.Duration
		kind error
	}{
		"while GitHub is silent": {removes, 10 * time.Second, 10 * time.Second, context.DeadlineExceeded},
		"while the client waits": {waits, 10 * time.Second, 11 * time.Second, context.DeadlineExceeded},
		"in its own time":        {waits, time.Hour, 31 * time.Second, ErrNoAnswer},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client, begun := clientOf(t, answers{dropRunner: silent}), time.Now()
				ctx, end := context.WithTimeout(t.Context(), tc.left)
				defer end()
				if err := tc.ask(ctx, client); !errors.Is(err, tc.kind) || time.Since(begun) != tc.took {
					t.Errorf("after %s: %v; want “%v” after %s", time.Since(begun), err, tc.kind, tc.took)
				}
				<-time.After(time.Minute)
			})
		})
	}
}

// TestWhatFailsForAMomentIsAskedAgain after a pause, but for what may have been done all the same
// and would be done twice.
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
		} {
			t.Run(u.name+", "+name, func(t *testing.T) {
				var asked atomic.Int32
				took, err := failure(t, u.name, answers{u.request: counted(&asked, inTurn(tc.answer, usual(u.request)))})
				switch {
				case !once[u.name] && (err != nil || asked.Load() != 2 || took < time.Second):
					t.Errorf("asked %d times in %s: %v; want it asked again after a second at least, and no error", asked.Load(), took, err)
				case once[u.name] && (!errors.Is(err, tc.kind) || asked.Load() != 1 || took != 0):
					t.Errorf("asked %d times in %s: %v; want it asked once, and “%v” at once", asked.Load(), took, err, tc.kind)
				}
			})
		}
	}
}

// TestWhatCreatesGetsItsTokenAgain: the exchange of the credential creates nothing that stays.
func TestWhatCreatesGetsItsTokenAgain(t *testing.T) {
	if _, err := failure(t, "NewRunner", answers{connecting: inTurn(says(http.StatusBadGateway, ""), usual(connecting))}); err != nil {
		t.Errorf("%v; want the runner", err)
	}
}

// broken is a transport that fails each request, or panics.
type broken struct{ panics bool }

func (b broken) RoundTrip(*http.Request) (*http.Response, error) {
	const said = "nothing at http://example.com/"
	if b.panics {
		panic(said)
	}
	return nil, errors.New(said)
}

// TestWhatBreaksBelowIsAnError with what it says and no address, also a panic of the client, which
// does not end the program.
func TestWhatBreaksBelowIsAnError(t *testing.T) {
	fails := func(t *testing.T, by broken, kind error) {
		client, err := NewClient(ClientConfig{ConfigURL: "https://example.com/acme/app",
			Credential: credential.Secret{Token: secret.Hide("t0ken")}, Transport: by})
		if err != nil {
			t.Fatal(err)
		}
		if e := asOurs(t, client.RemoveRunner(t.Context(), 5)); !errors.Is(e, kind) || e.Words != "nothing at [address]" {
			t.Errorf("error = %v; want “%v” and what it says, with no address", e, kind)
		}
	}
	synctest.Test(t, func(t *testing.T) { fails(t, broken{}, ErrNoAnswer) })
	fails(t, broken{panics: true}, ErrBroken) // net/http leaves a goroutine then, which a bubble waits for
}
