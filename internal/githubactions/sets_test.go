// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// second is the number of a runner group that the simulated GitHub has beside the
// default one.
const second = 2

// simulated runs a test against the simulated GitHub, with a client of an organization.
func simulated(t *testing.T, body func(*testing.T, *simulator.GitHub, *Client)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		github := simulator.New(simulator.Measured())
		github.Group("acme", simulator.RunnerGroup{Name: "Second"})
		body(t, github, at(t, github, "acme"))
	})
}

// at makes a client of an address of the simulated GitHub.
func at(t *testing.T, github *simulator.GitHub, name string) *Client {
	t.Helper()
	client, err := NewClient(ClientConfig{ConfigURL: "https://github.com/" + name,
		Credential: credential.Secret{Token: secret.Hide(simulator.Token)}, Transport: github.Transport(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client
}

// made makes a set that has to come out well.
func made(t *testing.T, c *Client, group int, name string, asked ...string) Set {
	t.Helper()
	set, err := c.MakeSet(t.Context(), group, name, asked)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// TestASetIsFoundByNameAndByNumber, and in the list of its group, as it was made. One that is not
// there is no error.
func TestASetIsFoundByNameAndByNumber(t *testing.T) {
	simulated(t, func(t *testing.T, _ *simulator.GitHub, c *Client) {
		made(t, c, 1, "linux", "small")
		set := made(t, c, second, "linux", "Java", "large")
		want := Set{ID: 2, Group: second, Name: "linux", Labels: []string{"Java", "large"}, Made: set.Made}
		if set.Made.IsZero() || !reflect.DeepEqual(set, want) {
			t.Fatalf("it made %+v; want %+v", set, want)
		}
		if got, found, err := c.SetNamed(t.Context(), second, "linux"); err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Errorf("by its name: %+v, %t, %v; want %+v", got, found, err, want)
		}
		if got, err := c.SetsOf(t.Context(), second); err != nil || !reflect.DeepEqual(got, []Set{want}) {
			t.Errorf("its group has %+v, %v; want %+v alone", got, err, want)
		}
		want.Counted = true
		if got, found, err := c.SetByID(t.Context(), set.ID); err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Errorf("by its number: %+v, %t, %v; want %+v", got, found, err, want)
		}
		_, named, unnamed := c.SetNamed(t.Context(), 1, "third")
		_, numbered, unnumbered := c.SetByID(t.Context(), 99)
		if err := errors.Join(unnamed, unnumbered); err != nil || named || numbered {
			t.Errorf("one that is not there: %t by its name, %t by its number, %v; want none, and no error", named, numbered, err)
		}
	})
}

// TestASetThatIsNotTheOneAskedForIsRefused, and given all the same, since its caller takes it away.
// Neither the order of its labels nor their case makes another one.
func TestASetThatIsNotTheOneAskedForIsRefused(t *testing.T) {
	const asIs = `"runnerSetting":{"disableUpdate":true},"labels":`
	for name, tc := range map[string]struct {
		has  string
		kind error
	}{
		"another order and case":  {asIs + `[{"name":"LARGE"},{"name":"Java"}]`, nil},
		"one label less":          {asIs + `[{"name":"java"}]`, ErrLabelsDropped},
		"one label more":          {asIs + `[{"name":"java"},{"name":"large"},{"name":"new"}]`, ErrLabelsDropped},
		"runners that may update": {`"labels":[{"name":"java"},{"name":"large"}]`, ErrFailed},
	} {
		synctest.Test(t, func(t *testing.T) {
			c := clientOf(t, answers{createSet: says(http.StatusOK, `{"id":7,"name":"new","runnerGroupId":1,`+tc.has+`}`)})
			if set, err := c.MakeSet(t.Context(), 1, "new", []string{"java", "Large"}); set.ID != 7 || !errors.Is(err, tc.kind) {
				t.Errorf("%s: %+v, %v; want the set 7, and “%v”", name, set, err, tc.kind)
			}
		})
	}
	synctest.Test(t, func(t *testing.T) { // It would get its name as its label.
		var asked atomic.Int32
		c := clientOf(t, answers{createSet: counted(&asked, usual(createSet))})
		if _, err := c.MakeSet(t.Context(), 1, "set", nil); !errors.Is(err, ErrFailed) || asked.Load() != 0 {
			t.Errorf("with no label: %v, after %d requests; want it refused with nothing asked", err, asked.Load())
		}
	})
}

// TestTheJobsOfASetAreCounted, also at zero. What is not said is not told as zero, by which a set
// would be taken away with its jobs.
func TestTheJobsOfASetAreCounted(t *testing.T) {
	for statistics, want := range map[string]Set{
		`{"totalAssignedJobs":3,"totalAvailableJobs":5}`: {Assigned: 3, Counted: true},
		`{"totalAssignedJobs":0}`:                        {Counted: true},
		`{"totalAvailableJobs":5}`:                       {},
	} {
		synctest.Test(t, func(t *testing.T) {
			c := clientOf(t, answers{readSet: says(http.StatusOK, strings.Replace(newSet, "{", `{"statistics":`+statistics+",", 1))})
			if got, _, err := c.SetByID(t.Context(), 7); err != nil || got.Assigned != want.Assigned || got.Counted != want.Counted {
				t.Errorf("of %s: %+v, %v; want %d jobs, and that known: %t", statistics, got, err, want.Assigned, want.Counted)
			}
		})
	}
}

// TestATargetThatIsGoneIsNoSetThatIsGone: a 404 in the exchange of the credential says
// nothing of the set, and neither does another refusal.
func TestATargetThatIsGoneIsNoSetThatIsGone(t *testing.T) {
	for request, tc := range map[string]struct {
		status int
		kind   error
	}{registering: {http.StatusNotFound, ErrNotFound}, readSet: {http.StatusForbidden, ErrRefused}} {
		if _, err := failure(t, "SetByID", answers{request: says(tc.status, "")}); !errors.Is(err, tc.kind) {
			t.Errorf("a %d to %s is told as %v; want “%v”", tc.status, request, err, tc.kind)
		}
	}
}
