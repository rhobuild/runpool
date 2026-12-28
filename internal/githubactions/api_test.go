// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/credential"
)

// pagesOf answers with each page in its turn, and from there on with the last one.
func pagesOf(asked *atomic.Int32, given ...string) http.HandlerFunc {
	var each []http.HandlerFunc
	for _, body := range given {
		each = append(each, says(http.StatusOK, body))
	}
	return counted(asked, inTurn(each...))
}

// TestAListIsWholeOrAnError: one that changes between two of its pages is read again from the
// first, and never told short.
func TestAListIsWholeOrAnError(t *testing.T) {
	one, two, both := `{"total_count":2,"repositories":[{"id":1}]}`, `{"total_count":2,"repositories":[{"id":2}]}`, []int64{1, 2}
	const none, short = `{"total_count":2,"repositories":[]}`, `{"total_count":1,"repositories":[{"id":1}]}`
	for name, tc := range map[string]struct {
		pages []string
		want  []int64 // nil is an error
		times int32
	}{
		"two pages":                          {[]string{one, two}, both, 2},
		"one that left meanwhile":            {[]string{one, short, one, two}, both, 4},
		"one that moved to the next page":    {[]string{one, one, one, two}, both, 4},
		"one that came meanwhile":            {[]string{one, `{"total_count":3,"repositories":[{"id":2}]}`, one, two}, both, 4},
		"one that is missing for a moment":   {[]string{one, none, one, two}, both, 4},
		"one that is always missing":         {[]string{one, none, one, none, one, none}, nil, 6},
		"one that is always there twice":     {[]string{one}, nil, 6},
		"more than it says":                  {[]string{`{"total_count":1,"repositories":[{"id":1},{"id":2}]}`}, nil, 3},
		"no count":                           {[]string{`{"repositories":[{"id":1}]}`}, nil, 1},
		"no number of one of them":           {[]string{`{"total_count":2,"repositories":[{"id":1},{}]}`}, nil, 1},
		"a second page that cannot be read":  {[]string{one, "["}, nil, 2},
		"a list of another kind, with a sum": {[]string{`{"total_count":2,"runners":[{"id":1},{"id":2}]}`}, nil, 3},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var asked atomic.Int32
				c := clientOf(t, answers{listAdmitted: pagesOf(&asked, tc.pages...)})
				c.at.Scope = address.Organization
				got, err := c.Admitted(t.Context(), 2)
				if !slices.Equal(got, tc.want) || asked.Load() != tc.times || (err == nil) != (tc.want != nil) {
					t.Errorf("%v, %v, after %d requests; want %v after %d", got, err, asked.Load(), tc.want, tc.times)
				}
				if err != nil && (!errors.Is(asOurs(t, err), ErrMalformed) || got != nil) {
					t.Errorf("%v, %v; want “%v”, and no part of the list", got, err, ErrMalformed)
				}
			})
		})
	}
}

// installationID is that of the App. It has more digits than an address in memory, which a value that
// is printed whole may have in it.
const installationID = 1_234_567_890_123_456_789

var exchangeToken = fmt.Sprintf("POST /api/v3/app/installations/%d/access_tokens", installationID)

// installed is the credential of the App.
func installed(t *testing.T) credential.Secret {
	t.Helper()
	return credential.Secret{App: &credential.AppKey{ClientID: "Iv1.abc", InstallationID: installationID, PrivateKey: privateKey(t)}}
}

// issuing gives tokens that serve for an hour, each with its number.
func issuing(asked *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		says(http.StatusCreated, fmt.Sprintf(`{"token":"%s-%d","expires_at":%q}`, marked, asked.Add(1),
			time.Now().Add(time.Hour).UTC().Format(time.RFC3339)))(w, r)
	}
}

// TestATokenOfAnAppServesUntilAMinuteBeforeItsEnd, and each call goes with the last one.
func TestATokenOfAnAppServesUntilAMinuteBeforeItsEnd(t *testing.T) {
	used := installed(t)
	synctest.Test(t, func(t *testing.T) {
		var asked atomic.Int32
		var with string
		c := clientWith(t, used, answers{exchangeToken: issuing(&asked), readAddress: func(w http.ResponseWriter, r *http.Request) {
			with = r.Header.Get("Authorization")
			usual(readAddress)(w, r)
		}})
		for _, step := range []struct {
			after time.Duration
			want  int32
		}{{0, 1}, {time.Minute, 1}, {58*time.Minute - time.Second, 1}, {time.Second, 2}, {time.Minute, 2}} {
			<-time.After(step.after)
			if _, err := c.Address(t.Context()); err != nil || asked.Load() != step.want || with != fmt.Sprintf("Bearer %s-%d", marked, step.want) {
				t.Errorf("%s later: %v, with %q after %d tokens; want the token %d", step.after, err, with, asked.Load(), step.want)
			}
		}
	})
}

// TestCallsThatNeedATokenTogetherAskForOne. A call that is told to end does not wait for it.
func TestCallsThatNeedATokenTogetherAskForOne(t *testing.T) {
	used := installed(t)
	synctest.Test(t, func(t *testing.T) {
		var asked atomic.Int32
		c := clientWith(t, used, answers{exchangeToken: func(w http.ResponseWriter, r *http.Request) {
			<-time.After(10 * time.Second)
			issuing(&asked)(w, r)
		}})
		begun := time.Now()
		var calls sync.WaitGroup
		for range 5 {
			calls.Go(func() {
				if _, err := c.Address(t.Context()); err != nil || time.Since(begun) != 10*time.Second {
					t.Errorf("after %s: %v; want the number when the token came", time.Since(begun), err)
				}
			})
		}
		synctest.Wait()
		brief, end := context.WithTimeout(t.Context(), time.Second)
		defer end()
		if _, err := c.Address(brief); !errors.Is(err, context.DeadlineExceeded) || time.Since(begun) != time.Second {
			t.Errorf("after %s: %v; want the end of its own context after 1s", time.Since(begun), err)
		}
		calls.Wait()
		if asked.Load() != 1 {
			t.Errorf("%d tokens were asked for; want one", asked.Load())
		}
	})
}

// TestATokenThatIsRefusedIsLeft, since what somebody permits an App is only in the tokens that come
// after. One that met a limit serves on.
func TestATokenThatIsRefusedIsLeft(t *testing.T) {
	used := installed(t)
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		kind   error
		tokens int32
	}{
		"a permission that is missing":       {says(http.StatusForbidden, `{"message":"Resource not accessible by integration"}`), ErrRefused, 2},
		"a token that was ended":             {says(http.StatusUnauthorized, ""), ErrRefused, 2},
		"a repository that it does not see":  {says(http.StatusNotFound, ""), ErrNotFound, 2},
		"a limit":                            {says(http.StatusForbidden, "", "Retry-After", "60"), ErrLimited, 1},
		"an answer that failed all the time": {says(http.StatusNotImplemented, ""), ErrFailed, 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var asked atomic.Int32
				c := clientWith(t, used, answers{exchangeToken: issuing(&asked), readAddress: inTurn(tc.answer, usual(readAddress))})
				if _, err := c.Address(t.Context()); !errors.Is(err, tc.kind) {
					t.Errorf("%v; want “%v”", err, tc.kind)
				}
				if _, err := c.Address(t.Context()); err != nil || asked.Load() != tc.tokens {
					t.Errorf("then %v, after %d tokens; want %d", err, asked.Load(), tc.tokens)
				}
			})
		})
	}
}

// TestATokenThatCannotBeHadIsToldAsWhatItIs, and one that does not say when it ends serves one call.
func TestATokenThatCannotBeHadIsToldAsWhatItIs(t *testing.T) {
	used := installed(t)
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		kind   error // nil is a token that serves
		times  int32 // of two calls
	}{
		"another key":        {says(http.StatusUnauthorized, `{"message":"A JSON web token could not be decoded"}`), ErrRefused, 2},
		"no installation":    {says(http.StatusNotFound, ""), ErrNotFound, 2},
		"no token":           {says(http.StatusCreated, `{}`), ErrMalformed, 2},
		"no end":             {says(http.StatusCreated, `{"token":"one"}`), nil, 2},
		"no answer":          {silent, ErrNoAnswer, 2},
		"a moment's failure": {inTurn(says(http.StatusBadGateway, ""), usual(exchangeToken)), nil, 3},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var asked atomic.Int32
				c := clientWith(t, used, answers{exchangeToken: counted(&asked, tc.answer)})
				for range 2 {
					if _, err := c.Address(t.Context()); !errors.Is(err, tc.kind) {
						t.Errorf("%v; want “%v”", err, tc.kind)
					} else if err != nil && strings.Contains(fmt.Sprintf("%+v", *asOurs(t, err)), strconv.Itoa(installationID)) {
						t.Errorf("%+v tells the installation", err)
					}
				}
				if asked.Load() != tc.times {
					t.Errorf("the token was asked for %d times; want %d", asked.Load(), tc.times)
				}
			})
		})
	}
}

// TestNothingTellsAnAddressNorAToken, whichever of the calls of an App fails and however it does.
func TestNothingTellsAnAddressNorAToken(t *testing.T) {
	used := installed(t)
	for _, u := range uses {
		if !slices.Contains([]string{readAddress, listGroups, listAdmitted, listRunners}, u.request) {
			continue
		}
		for _, fails := range []string{exchangeToken, u.request} {
			for name, answer := range broken {
				t.Run(u.name+", "+fails+", "+name, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						var asked atomic.Int32
						changed := answers{exchangeToken: issuing(&asked)}
						changed[fails] = answer
						c := clientWith(t, used, changed)
						err := u.ask(t.Context(), c)
						if told := fmt.Sprintf("%v, %+v", err, *asOurs(t, err)); strings.Contains(told, marked) || strings.Contains(told, "acme") {
							t.Errorf("a token or the address is in %s", told)
						}
						if kept := fmt.Sprintf("%+v, %+v", *c, *c.app); strings.Contains(kept, marked) {
							t.Errorf("a token is in %s", kept)
						}
					})
				})
			}
		}
	}
}

// TestALimitIsToldWithItsPause, by whichever header has it, and never waited for past the call.
func TestALimitIsToldWithItsPause(t *testing.T) {
	in := func(pause time.Duration) string { return strconv.FormatInt(time.Now().Add(pause).Unix(), 10) }
	for name, tc := range map[string]struct {
		status  int
		body    string
		headers func() []string
		kind    error
		pause   time.Duration
	}{
		"for a time":      {http.StatusForbidden, "", func() []string { return []string{"Retry-After", "90"} }, ErrLimited, 90 * time.Second},
		"until the hour":  {http.StatusForbidden, "", func() []string { return []string{"X-RateLimit-Remaining", "0", "X-RateLimit-Reset", in(time.Hour)} }, ErrLimited, time.Hour},
		"by another code": {http.StatusTooManyRequests, "", func() []string { return []string{"X-RateLimit-Remaining", "0", "X-RateLimit-Reset", in(time.Hour)} }, ErrLimited, time.Hour},
		"by its words":    {http.StatusForbidden, `{"message":"You have exceeded a secondary rate limit."}`, func() []string { return nil }, ErrLimited, 0},
		"by its words, with calls that are left": {http.StatusForbidden, `{"message":"You have exceeded a secondary rate limit."}`, func() []string {
			return []string{"X-RateLimit-Remaining", "4999", "X-RateLimit-Reset", in(time.Hour)}
		}, ErrLimited, 0},
		"for a time, before the hour": {http.StatusForbidden, "", func() []string {
			return []string{"Retry-After", "90", "X-RateLimit-Remaining", "0", "X-RateLimit-Reset", in(time.Hour)}
		}, ErrLimited, 90 * time.Second},
		"with no pause": {http.StatusTooManyRequests, "", func() []string { return nil }, ErrLimited, 0},
		"a refusal, with calls that are left": {http.StatusForbidden, "", func() []string {
			return []string{"X-RateLimit-Remaining", "4999", "X-RateLimit-Reset", in(time.Hour)}
		}, ErrRefused, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var asked atomic.Int32
				c, begun := clientOf(t, answers{readAddress: counted(&asked, says(tc.status, tc.body, tc.headers()...))}), time.Now()
				_, err := c.Address(t.Context())
				if e := asOurs(t, err); !errors.Is(e, tc.kind) || e.RetryAfter != tc.pause || asked.Load() != 1 || time.Since(begun) != 0 {
					t.Errorf("%v, with a pause of %s, after %d requests in %s; want “%v” with one of %s, at once",
						err, e.RetryAfter, asked.Load(), time.Since(begun), tc.kind, tc.pause)
				}
			})
		})
	}
}

// TestACallIsAskedFiveTimesAtMost, however short the pause is, and what is refused once, also
// when its words are cut.
func TestACallIsAskedFiveTimesAtMost(t *testing.T) {
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		kind   error
		times  int32
	}{
		"a failure that goes on": {says(http.StatusServiceUnavailable, "", "Retry-After", "0"), ErrFailed, 5},
		"a limit that goes on":   {says(http.StatusTooManyRequests, "", "Retry-After", "1"), ErrLimited, 5},
		"a refusal that is cut":  {cut(http.StatusNotFound, `{"message":`), ErrNotFound, 1},
	} {
		t.Run(name, func(t *testing.T) {
			var asked atomic.Int32
			if err := failure(t, "Address", answers{readAddress: counted(&asked, tc.answer)}); !errors.Is(asOurs(t, err), tc.kind) || asked.Load() != tc.times {
				t.Errorf("%v, after %d requests; want “%v” after %d", err, asked.Load(), tc.kind, tc.times)
			}
		})
	}
}

// TestAPauseEndsWithItsCaller, who may be told to stop while the call waits to ask again.
func TestAPauseEndsWithItsCaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, begun := clientOf(t, answers{readAddress: says(http.StatusServiceUnavailable, "", "Retry-After", "20")}), time.Now()
		ctx, end := context.WithCancel(t.Context())
		time.AfterFunc(5*time.Second, end)
		if _, err := c.Address(ctx); !errors.Is(err, context.Canceled) || time.Since(begun) != 5*time.Second {
			t.Errorf("after %s: %v; want the end of the context after 5s", time.Since(begun), err)
		}
	})
}

// TestGitHubIsToldWhoAsks, and by which version of its calls.
func TestGitHubIsToldWhoAsks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var got http.Header
		c := clientOf(t, answers{readAddress: func(w http.ResponseWriter, r *http.Request) {
			got = r.Header
			usual(readAddress)(w, r)
		}})
		if _, err := c.Address(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got.Get("Authorization") != "Bearer "+marked+"-credential" || got.Get("X-GitHub-Api-Version") != "2022-11-28" ||
			got.Get("Accept") != "application/vnd.github+json" || !strings.HasPrefix(got.Get("User-Agent"), "runpool/") {
			t.Errorf("the headers are %v; want the credential, the version of the API and the name of the program", got)
		}
	})
}

// TestAKeyOfAnAppHasTwoForms, and what is in neither is told with nothing of it.
func TestAKeyOfAnAppHasTwoForms(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	written := func(kind string, form []byte) string {
		return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: form}))
	}
	other, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"PKCS #1": written("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key)), "PKCS #8": written("PRIVATE KEY", other),
	} {
		if read, err := keyIn(text); err != nil || !read.Equal(key) {
			t.Errorf("in %s: %v; want the key", name, err)
		}
	}
	for name, text := range map[string]string{
		"no PEM": marked, "nothing that is a key": written("PRIVATE KEY", []byte(marked)),
		"the public one": written("RSA PUBLIC KEY", x509.MarshalPKCS1PublicKey(&key.PublicKey)),
	} {
		if _, err := keyIn(text); err == nil || strings.Contains(err.Error(), marked) {
			t.Errorf("%s: %v; want it refused, and not shown", name, err)
		}
	}
}
