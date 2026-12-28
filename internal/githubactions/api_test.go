// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// TestAListIsWholeOrAnError: one that changes between two of its pages is read again from the
// first, and never told short.
func TestAListIsWholeOrAnError(t *testing.T) {
	page := func(total, id int) string {
		return fmt.Sprintf(`{"total_count":%d,"runner_groups":[{"id":%d,"name":"g","default":false,"visibility":"all","allows_public_repositories":false}]}`, total, id)
	}
	one, two, none := page(2, 1), page(2, 2), `{"total_count":2,"runner_groups":[]}`
	for name, tc := range map[string]struct {
		pages []string // the last one stays
		whole bool
		asked string // the number of each page
	}{
		"two pages":                       {[]string{one, two}, true, "12"},
		"one that left meanwhile":         {[]string{one, page(1, 2), one, two}, true, "1212"},
		"one that moved to the next page": {[]string{one, one, one, two}, true, "1212"},
		"one that is always missing":      {[]string{one, none, one, none, one, none}, false, "121212"},
		"no count":                        {[]string{`{"runner_groups":[]}`}, false, "1"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var each []http.HandlerFunc
				for _, body := range tc.pages {
					each = append(each, says(http.StatusOK, body))
				}
				asked, answer := "", inTurn(each...)
				got, err := ofOrganization(clientOf(t, answers{listGroups: func(w http.ResponseWriter, r *http.Request) {
					asked += r.FormValue("page")
					answer(w, r)
				}})).Groups(t.Context())
				if whole := err == nil && len(got) == 2 && got[0].ID == 1 && got[1].ID == 2; whole != tc.whole || asked != tc.asked {
					t.Errorf("%+v, %v, after the pages %s; want both groups: %t, after %s", got, err, asked, tc.whole, tc.asked)
				}
				if err != nil && (!errors.Is(asOurs(t, err), ErrMalformed) || got != nil) {
					t.Errorf("%+v, %v; want “%v”, and no part of the list", got, err, ErrMalformed)
				}
			})
		})
	}
}

// issuing gives tokens that serve for an hour, each with its number.
func issuing(asked *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		says(http.StatusCreated, fmt.Sprintf(`{"token":"%s-%d","expires_at":%q}`, marked, asked.Add(1),
			time.Now().Add(time.Hour).UTC().Format(time.RFC3339)))(w, r)
	}
}

// TestATokenOfAnAppServesUntilAMinuteBeforeItsEnd. Calls that need one together ask for one.
func TestATokenOfAnAppServesUntilAMinuteBeforeItsEnd(t *testing.T) {
	used := installed(t)
	synctest.Test(t, func(t *testing.T) {
		var asked atomic.Int32
		c := clientWith(t, used, answers{exchangeToken: issuing(&asked), readAddress: func(w http.ResponseWriter, r *http.Request) {
			if with := r.Header.Get("Authorization"); with != fmt.Sprintf("Bearer %s-%d", marked, asked.Load()) {
				t.Errorf("a call goes with %q after %d tokens; want the last one", with, asked.Load())
			}
			usual(readAddress)(w, r)
		}})
		for _, step := range []struct {
			after time.Duration
			want  int32
		}{{0, 1}, {59*time.Minute - time.Second, 1}, {time.Second, 2}} {
			<-time.After(step.after)
			var calls sync.WaitGroup
			for range 3 {
				calls.Go(func() {
					if _, err := c.Address(t.Context()); err != nil {
						t.Error(err)
					}
				})
			}
			if calls.Wait(); asked.Load() != step.want {
				t.Errorf("%s later there were %d tokens; want %d", step.after, asked.Load(), step.want)
			}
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
		"a permission that is missing": {says(http.StatusForbidden, ""), ErrRefused, 2},
		"a limit":                      {says(http.StatusForbidden, "", "Retry-After", "60"), ErrLimited, 1},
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

// TestATokenThatCannotBeHadIsToldAsWhatItIs, by the kind of what GitHub answered to the App. The
// next call asks for one again.
func TestATokenThatCannotBeHadIsToldAsWhatItIs(t *testing.T) {
	used := installed(t)
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		kind   error
	}{
		"another key": {says(http.StatusUnauthorized, ""), ErrRefused},
		"no token":    {says(http.StatusCreated, `{}`), ErrMalformed},
	} {
		synctest.Test(t, func(t *testing.T) {
			c := clientWith(t, used, answers{exchangeToken: inTurn(tc.answer, usual(exchangeToken))})
			if _, err := c.Address(t.Context()); !errors.Is(err, tc.kind) {
				t.Errorf("%s: %v; want “%v”", name, err, tc.kind)
			}
			if _, err := c.Address(t.Context()); err != nil {
				t.Errorf("%s, and then a good one: %v", name, err)
			}
		})
	}
}

// TestACallOfTheRESTAPIIsAskedFiveTimesAtMost, however short the pause is that GitHub asks for.
func TestACallOfTheRESTAPIIsAskedFiveTimesAtMost(t *testing.T) {
	var asked atomic.Int32
	_, err := failure(t, "Address", answers{readAddress: counted(&asked, says(http.StatusServiceUnavailable, "", "Retry-After", "0"))})
	if !errors.Is(err, ErrFailed) || asked.Load() != 5 {
		t.Errorf("%v, after %d requests; want “%v” after 5", err, asked.Load(), ErrFailed)
	}
}
