// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// second is the number of a runner group that the simulated GitHub has beside the
// default one.
const second = 2

// simulated runs a test against the simulated GitHub, with a client of an organization.
func simulated(t *testing.T, change func(*simulator.Behavior), body func(*testing.T, *simulator.GitHub, *Client)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		behavior := simulator.Measured()
		change(&behavior)
		github := simulator.New(behavior)
		github.Group("acme", simulator.RunnerGroup{Name: "Second"})
		client, err := NewClient(ClientConfig{ConfigURL: "https://github.com/acme",
			Credential: credential.Secret{Token: secret.Hide(simulator.Token)}, Transport: github.Transport(t)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(client.Close)
		body(t, github, client)
	})
}

func asMeasured(*simulator.Behavior) {}

// made makes a set that has to come out well.
func made(t *testing.T, c *Client, group int, name string, asked ...string) Set {
	t.Helper()
	set, err := c.MakeSet(t.Context(), group, name, asked)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// TestASetIsFoundByNameAndByNumber, and in the list of its group, as it was made. One that
// is not there is no error.
func TestASetIsFoundByNameAndByNumber(t *testing.T) {
	simulated(t, asMeasured, func(t *testing.T, _ *simulator.GitHub, c *Client) {
		other := made(t, c, 1, "linux", "small")
		<-time.After(time.Hour)
		set := made(t, c, second, "linux", "Java", "large")
		want := Set{ID: set.ID, Group: second, Name: "linux", Labels: []string{"Java", "large"}, Made: set.Made}
		if set.ID == other.ID || set.Made.Sub(other.Made) != time.Hour || !reflect.DeepEqual(set, want) {
			t.Fatalf("it made %+v after %+v; want %+v, an hour later and with a number of its own", set, other, want)
		}
		if got, found, err := c.SetNamed(t.Context(), second, "linux"); err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Errorf("by its name: %+v, %t, %v; want %+v", got, found, err, want)
		}
		third := made(t, c, second, "third", "arm64")
		if got, err := c.SetsOf(t.Context(), second); err != nil || !reflect.DeepEqual(got, []Set{want, third}) {
			t.Errorf("the group has %+v, %v; want %+v and %+v", got, err, want, third)
		}
		want.Counted = true
		if got, found, err := c.SetByID(t.Context(), set.ID); err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Errorf("by its number: %+v, %t, %v; want %+v", got, found, err, want)
		}
		if got, found, err := c.SetNamed(t.Context(), 1, "third"); err != nil || found {
			t.Errorf("a name that is of another group: %+v, %t, %v; want none, and no error", got, found, err)
		}
		if got, found, err := c.SetByID(t.Context(), 99); err != nil || found {
			t.Errorf("a number that no set has: %+v, %t, %v; want none, and no error", got, found, err)
		}
	})
}

// TestAServerThatDropsLabelsIsRefused, with what is needed to take the set away and to say why.
func TestAServerThatDropsLabelsIsRefused(t *testing.T) {
	simulated(t, func(b *simulator.Behavior) { b.DropsLabels = true }, func(t *testing.T, _ *simulator.GitHub, c *Client) {
		set, err := c.MakeSet(t.Context(), 1, "set", []string{"java", "large"})
		if e := asOurs(t, err); !errors.Is(e, ErrLabelsDropped) || !slices.Equal(set.Labels, []string{"set"}) ||
			e.Error() != `create scale set "set": the server gave it other labels: it has set, and was asked for java, large` {
			t.Errorf("%+v, %v; want the set as it is, and both lists", set, err)
		}
		if err := c.DeleteScaleSet(t.Context(), set.ID); err != nil {
			t.Errorf("the set %d cannot be taken away: %v", set.ID, err)
		}
	})
}

// TestTheLabelsAreComparedAsGitHubDoes: neither their order nor their case makes another
// list, and one that is there twice is one.
func TestTheLabelsAreComparedAsGitHubDoes(t *testing.T) {
	asked := []string{"java", "Large", "java"}
	for name, tc := range map[string]struct {
		labels string
		same   bool
	}{
		"another order and case": {`"labels":[{"name":"LARGE"},{"name":"Java"}]`, true},
		"one of them":            {`"labels":[{"name":"java"}]`, false},
		"one more":               {`"labels":[{"name":"java"},{"name":"large"},{"name":"new"}]`, false},
		"another one":            {`"labels":[{"name":"java"},{"name":"larger"}]`, false},
		"none":                   {`"labels":[]`, false},
		"nothing of them":        {`"labels":null`, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := clientOf(t, answers{createSet: says(http.StatusOK,
					`{"id":7,"name":"new","runnerGroupId":1,"runnerSetting":{"disableUpdate":true},`+tc.labels+`}`)})
				set, err := c.MakeSet(t.Context(), 1, "new", asked)
				if set.ID != 7 || tc.same != (err == nil) || !tc.same && !errors.Is(err, ErrLabelsDropped) {
					t.Errorf("%+v, %v; want the set 7, and the lists taken for the same: %t", set, err, tc.same)
				}
			})
		})
	}
}

// TestBothListsFitInTheError, however long the first of them is.
func TestBothListsFitInTheError(t *testing.T) {
	long := strings.Repeat("a", 300)
	text := differ([]string{long, "http://example.com/" + marked}, []string{"java", long})
	if len(text) > wordsLimit || !strings.Contains(text, ", and was asked for java, aaa") || strings.Contains(text, marked) {
		t.Errorf("%q has %d bytes; want both lists in %d", text, len(text), wordsLimit)
	}
	if text := differ(nil, []string{"java"}); text != "it has none, and was asked for java" {
		t.Errorf("a set with no labels is told as %q", text)
	}
}

// TestASetWhoseRunnersMayUpdateIsRefused, with the set, which its caller takes away.
func TestASetWhoseRunnersMayUpdateIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := clientOf(t, answers{createSet: says(http.StatusOK, strings.Replace(newSet, "true", "false", 1))})
		set, err := c.MakeSet(t.Context(), 1, "new", []string{"java"})
		if e := asOurs(t, err); set.ID != 7 || !set.Updates || !errors.Is(e, ErrFailed) || e.Words != "its runners may update themselves" {
			t.Errorf("%+v, %v; want the set 7, and that its runners may update themselves", set, err)
		}
		if set, _, err := c.SetNamed(t.Context(), 1, "old"); err != nil || !set.Updates {
			t.Errorf("%+v, %v; want it said of a set that is found too", set, err)
		}
	})
}

// TestASetWithNoLabelIsNotMade: GitHub is not asked, since it would be for another set.
func TestASetWithNoLabelIsNotMade(t *testing.T) {
	simulated(t, asMeasured, func(t *testing.T, github *simulator.GitHub, c *Client) {
		set, err := c.MakeSet(t.Context(), 1, "set", nil)
		if e := asOurs(t, err); !errors.Is(e, ErrFailed) || e.Words != "it was given no label" || set.ID != 0 || len(github.Calls()) != 0 {
			t.Errorf("%+v, %v, after %v; want it refused with nothing asked", set, err, github.Calls())
		}
	})
}

// TestALostSetIsFoundByItsName: a set is asked for once, and its error says whether it may
// be there all the same.
func TestALostSetIsFoundByItsName(t *testing.T) {
	for name, tc := range map[string]struct {
		fault  simulator.Fault
		kind   error
		status int
		there  bool
	}{
		"an answer that is cut":           {simulator.Cut(1), ErrNoAnswer, 0, true},
		"a gateway that failed":           {simulator.Done(1, http.StatusBadGateway), ErrFailed, http.StatusBadGateway, true},
		"an answer with no number":        {simulator.Without(1, "id"), ErrMalformed, http.StatusOK, true},
		"a refusal":                       {simulator.Times(1, http.StatusBadRequest), ErrFailed, http.StatusBadRequest, false},
		"a credential that is not enough": {simulator.Times(1, http.StatusForbidden), ErrRefused, http.StatusForbidden, false},
	} {
		t.Run(name, func(t *testing.T) {
			simulated(t, asMeasured, func(t *testing.T, github *simulator.GitHub, c *Client) {
				github.Break(simulator.Create, tc.fault)
				set, err := c.MakeSet(t.Context(), 1, "set", []string{"java"})
				if e := asOurs(t, err); !errors.Is(e, tc.kind) || e.Status != tc.status || set.ID != 0 {
					t.Errorf("%+v, %v; want “%v” with the status %d, and no set", set, err, tc.kind, tc.status)
				}
				times := 0
				for _, call := range github.Calls() {
					if call.Route == simulator.Create {
						times++
					}
				}
				got, found, err := c.SetNamed(t.Context(), 1, "set")
				if err != nil || found != tc.there || times != 1 {
					t.Errorf("asked for %d times, and then %+v, %t, %v; want it asked for once, and there: %t", times, got, found, err, tc.there)
				}
			})
		})
	}
}

func TestANameThatIsTakenIsToldAsOne(t *testing.T) {
	simulated(t, asMeasured, func(t *testing.T, _ *simulator.GitHub, c *Client) {
		made(t, c, 1, "set", "java")
		if set, err := c.MakeSet(t.Context(), 1, "set", []string{"java"}); !errors.Is(err, ErrSetExists) || set.ID != 0 {
			t.Errorf("%+v, %v; want “%v”, and no set", set, err, ErrSetExists)
		}
	})
}

// TestOnlyAReadingCountsTheJobs, also at zero. What is not said is not told as zero.
func TestOnlyAReadingCountsTheJobs(t *testing.T) {
	const zero = `{"id":7,"name":"new","runnerGroupId":1,"labels":[{"name":"java"}],"runnerSetting":{"disableUpdate":true},"statistics":`
	for name, tc := range map[string]struct {
		statistics string
		jobs       int
		counted    bool
	}{
		"some":           {`{"totalAssignedJobs":3,"totalAvailableJobs":5}`, 3, true},
		"none":           {`{"totalAssignedJobs":0}`, 0, true},
		"no number":      {`{"totalAvailableJobs":5}`, 0, false},
		"a wrong number": {`{"totalAssignedJobs":-1}`, 0, false},
		"nothing":        {`null`, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				one := zero + tc.statistics + "}"
				list := says(http.StatusOK, `{"count":1,"value":[`+one+`]}`)
				c := clientOf(t, answers{createSet: says(http.StatusOK, one), readSet: says(http.StatusOK, one), findSet: list})
				if set, _, err := c.SetByID(t.Context(), 7); err != nil || set.Assigned != tc.jobs || set.Counted != tc.counted {
					t.Errorf("by its number: %+v, %v; want %d jobs, and that known: %t", set, err, tc.jobs, tc.counted)
				}
				named, _, failed := c.SetNamed(t.Context(), 1, "new")
				all, unlisted := c.SetsOf(t.Context(), 1)
				if err := errors.Join(failed, unlisted); err != nil {
					t.Fatal(err)
				}
				for _, set := range append(all, named, made(t, c, 1, "new", "java")) {
					if set.Assigned != 0 || set.Counted {
						t.Errorf("%+v; want a set that does not know its jobs", set)
					}
				}
			})
		})
	}
}

// TestAnIncompleteAnswerIsNoSet, and no part of a list.
func TestAnIncompleteAnswerIsNoSet(t *testing.T) {
	const whole = `{"id":7,"name":"new","runnerGroupId":1,"labels":[{"name":"java"}],"runnerSetting":{"disableUpdate":true}}`
	in := func(count, sets string) string { return `{"count":` + count + `,"value":[` + sets + `]}` }
	for name, tc := range map[string]struct{ use, request, body, words string }{
		"a new one":                  {"MakeSet", createSet, `{"id":7,"name":"new"}`, "it has no id, no name or no group"},
		"nothing by a number":        {"SetByID", readSet, `null`, "it has no id, no name or no group"},
		"no number":                  {"SetByID", readSet, strings.Replace(whole, "7", "0", 1), "it has no id, no name or no group"},
		"no name":                    {"SetByID", readSet, strings.Replace(whole, "new", "", 1), "it has no id, no name or no group"},
		"no group":                   {"SetByID", readSet, strings.Replace(whole, `"runnerGroupId":1`, `"runnerGroupId":0`, 1), "it has no id, no name or no group"},
		"one by its name":            {"SetNamed", findSet, in("1", `{"id":7}`), "it has no id, no name or no group"},
		"nobody says that none is":   {"SetNamed", findSet, `{}`, "it has no count"},
		"one in a list":              {"SetsOf", findSet, in("2", whole+`,{"id":8}`), "it has no id, no name or no group"},
		"a part of a list":           {"SetsOf", findSet, in("2", whole), "it has no count, or not as many sets"},
		"more than a list says":      {"SetsOf", findSet, in("1", whole+","+whole), "it has no count, or not as many sets"},
		"a list that does not count": {"SetsOf", findSet, `{"value":[` + whole + `]}`, "it has no count, or not as many sets"},
	} {
		t.Run(name, func(t *testing.T) {
			if e := asOurs(t, failure(t, tc.use, answers{tc.request: says(http.StatusOK, tc.body)})); !errors.Is(e, ErrMalformed) || e.Words != tc.words {
				t.Errorf("%v; want “%v: %s”", e, ErrMalformed, tc.words)
			}
		})
	}
	synctest.Test(t, func(t *testing.T) {
		c := clientOf(t, answers{findSet: says(http.StatusOK, in("2", whole+`,{"id":8}`))})
		if all, err := c.SetsOf(t.Context(), 1); err == nil || all != nil {
			t.Errorf("%+v, %v; want no part of the list", all, err)
		}
	})
}

// TestAListIsReadAsTheClientReadsIt: what the client takes is not refused for its form.
func TestAListIsReadAsTheClientReadsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := clientOf(t, answers{findSet: says(http.StatusOK,
			`{"Count":0,"Count":1,"Value":[{"Id":7,"Name":"new","RunnerGroupId":1,"Labels":[{"Name":"`+"\xff"+`"}]}]}`)})
		if all, err := c.SetsOf(t.Context(), 1); err != nil || len(all) != 1 || all[0].ID != 7 {
			t.Errorf("%+v, %v; want the set 7", all, err)
		}
	})
}

// TestATargetThatIsGoneIsNoSetThatIsGone: a 404 in the exchange of the credential says
// nothing of the set, and neither does another refusal.
func TestATargetThatIsGoneIsNoSetThatIsGone(t *testing.T) {
	gone := says(http.StatusNotFound, "")
	for name, tc := range map[string]struct {
		changed answers
		kind    error
	}{
		"the set":                       {answers{readSet: gone}, nil},
		"the target":                    {answers{registering: gone}, ErrNotFound},
		"nothing, since it is refused":  {answers{readSet: says(http.StatusForbidden, "")}, ErrRefused},
		"nothing, since no answer came": {answers{readSet: dies}, ErrNoAnswer},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				if _, found, err := clientOf(t, tc.changed).SetByID(t.Context(), 7); found || !errors.Is(err, tc.kind) {
					t.Errorf("%t, %v; want “%v”", found, err, tc.kind)
				}
			})
		})
	}
}

// TestASetThatCannotBeAskedForIsNotGone: with an address that is none and a token that
// serves, the call ends before its first request.
func TestASetThatCannotBeAskedForIsNotGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := clientOf(t, answers{connecting: func(w http.ResponseWriter, r *http.Request) {
			said := httptest.NewRecorder()
			usual(connecting)(said, r)
			says(http.StatusOK, strings.Replace(said.Body.String(), "example.com", "example.com:x", 1))(w, r)
		}})
		for range 2 {
			if set, found, err := c.SetByID(t.Context(), 7); found || !errors.Is(err, ErrMalformed) {
				t.Errorf("%+v, %t, %v; want “%v”", set, found, err, ErrMalformed)
			}
		}
	})
}
