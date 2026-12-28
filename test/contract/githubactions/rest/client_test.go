// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

const repository = rest.Repository("acme/app")

const (
	workflow = "probe.yml"
	run      = 42
)

// github is a client of a GitHub that answers as the test says, with no
// network.
func github(t *testing.T, token rest.TokenSource, answer http.HandlerFunc) *rest.Client {
	t.Helper()
	return rest.New(token, httptest.NewTestServer(t, answer).Client())
}

// answering is a client whose every call gets one status and one body.
func answering(t *testing.T, status int, body string) *rest.Client {
	t.Helper()
	return github(t, rest.Fixed("a-token"), func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	})
}

// calls are all that a client can ask, each with what it gives as text.
var calls = []struct {
	name, method, address, sent string // of the request
	route                       string // as an error names it
	answer, gives               string
	call                        func(context.Context, *rest.Client) (string, error)
}{
	{
		name: "start a workflow", method: http.MethodPost, address: "/repos/acme/app/actions/workflows/probe.yml/dispatches",
		sent:   `{"inputs":{"runner_label":"small"},"ref":"main","return_run_details":true}`,
		route:  "/repos/{repository}/actions/workflows/{file}/dispatches",
		answer: `{"workflow_run_id":42,"run_url":"https://api.github.com/repos/acme/app/actions/runs/42"}`, gives: "42",
		call: func(ctx context.Context, c *rest.Client) (string, error) {
			started, err := c.Dispatch(ctx, repository, workflow, map[string]string{"runner_label": "small"})
			return fmt.Sprint(started), err
		},
	},
	{
		name: "read a run", method: http.MethodGet, address: "/repos/acme/app/actions/runs/42",
		route:  "/repos/{repository}/actions/runs/{run}",
		answer: `{"id":42,"status":"completed","conclusion":"success"}`, gives: "completed success",
		call: func(ctx context.Context, c *rest.Client) (string, error) {
			now, err := c.Run(ctx, repository, run)
			return now.Status + " " + now.Conclusion, err
		},
	},
	{
		name: "cancel a run", method: http.MethodPost, address: "/repos/acme/app/actions/runs/42/cancel",
		route:  "/repos/{repository}/actions/runs/{run}/cancel",
		answer: `{}`,
		call: func(ctx context.Context, c *rest.Client) (string, error) {
			return "", c.Cancel(ctx, repository, run)
		},
	},
	{
		// The content is that of a file with the word "probe", in lines as
		// GitHub cuts it.
		name: "read a file", method: http.MethodGet, address: "/repos/acme/app/contents/.github/workflows/probe.yml",
		route:  "/repos/{repository}/contents/{path}",
		answer: `{"encoding":"base64","content":"cHJv\nYmU=\n"}`,
		gives:  "ba9c736f19e7f60b7f6764adb0b7908c0a2b394e09b6c09863528c7f2bc86095",
		call: func(ctx context.Context, c *rest.Client) (string, error) {
			return c.Digest(ctx, repository, ".github/workflows/"+workflow)
		},
	},
	{
		name: "read the jobs of a run", method: http.MethodGet, address: "/repos/acme/app/actions/runs/42/jobs?filter=all&per_page=100&page=1",
		route: "/repos/{repository}/actions/runs/{run}/jobs?filter=all&per_page=100&page=1",
		answer: `{"total_count":2,"jobs":[
			{"name":"first","status":"completed","conclusion":"success","runner_name":"r-1","run_attempt":2,
			 "created_at":"2026-12-25T10:00:00Z","started_at":"2026-12-25T10:00:07Z","completed_at":"2026-12-25T10:01:00Z"},
			{"name":"second","status":"queued","conclusion":null,"runner_name":null,"run_attempt":1,
			 "created_at":"2026-12-25T10:00:00Z","started_at":"2026-12-25T10:00:00Z","completed_at":null}]}`,
		gives: "[{first completed success r-1 2 10:00:00 10:00:07 10:01:00} {second queued   1 10:00:00 10:00:00 00:00:00}]",
		call: func(ctx context.Context, c *rest.Client) (string, error) {
			jobs, err := c.Jobs(ctx, repository, run)
			var said []string
			for _, j := range jobs {
				said = append(said, fmt.Sprintf("{%s %s %s %s %d %s %s %s}", j.Name, j.Status, j.Conclusion, j.Runner, j.Attempt,
					j.Created.Format(time.TimeOnly), j.Started.Format(time.TimeOnly), j.Completed.Format(time.TimeOnly)))
			}
			return fmt.Sprint(said), err
		},
	},
	{
		name: "read a runner of an organization", method: http.MethodGet, address: "/orgs/acme/actions/runners/9",
		route:  "/orgs/{organization}/actions/runners/{runner}",
		answer: `{"id":9,"name":"r-1","status":"online","busy":true}`, gives: "{online true}",
		call: func(ctx context.Context, c *rest.Client) (string, error) {
			now, err := c.Runner(ctx, rest.OfOrganization("acme"), 9)
			return fmt.Sprint(now), err
		},
	},
	{
		name: "read a runner of a repository", method: http.MethodGet, address: "/repos/acme/app/actions/runners/9",
		route:  "/repos/{repository}/actions/runners/{runner}",
		answer: `{"id":9,"name":"r-1","status":"offline","busy":false}`, gives: "{offline false}",
		call: func(ctx context.Context, c *rest.Client) (string, error) {
			now, err := c.Runner(ctx, rest.OfRepository(repository), 9)
			return fmt.Sprint(now), err
		},
	},
	{
		name: "make a group", method: http.MethodPost, address: "/orgs/acme/actions/runner-groups",
		sent:   `{"name":"some","selected_repository_ids":[7,8],"visibility":"selected"}`,
		route:  "/orgs/{organization}/actions/runner-groups",
		answer: `{"id":3,"name":"some","visibility":"selected"}`, gives: "3",
		call: func(ctx context.Context, c *rest.Client) (string, error) {
			group, err := c.NewGroup(ctx, "acme", "some", []int64{7, 8})
			return fmt.Sprint(group), err
		},
	},
	{
		name: "read the groups of an organization", method: http.MethodGet, address: "/orgs/acme/actions/runner-groups?per_page=100&page=1",
		route:  "/orgs/{organization}/actions/runner-groups?per_page=100&page=1",
		answer: `{"total_count":2,"runner_groups":[{"id":1,"name":"Default"},{"id":3,"name":"some"}]}`, gives: "[1 3]",
		call: func(ctx context.Context, c *rest.Client) (string, error) {
			there, err := c.Groups(ctx, "acme")
			return fmt.Sprint(there), err
		},
	},
	{
		name: "read the repositories of a group", method: http.MethodGet, address: "/orgs/acme/actions/runner-groups/3/repositories?per_page=100&page=1",
		route:  "/orgs/{organization}/actions/runner-groups/{group}/repositories?per_page=100&page=1",
		answer: `{"total_count":2,"repositories":[{"id":7,"full_name":"acme/app"},{"id":8,"full_name":"acme/site"}]}`, gives: "[7 8]",
		call: func(ctx context.Context, c *rest.Client) (string, error) {
			served, err := c.GroupRepositories(ctx, "acme", 3)
			return fmt.Sprint(served), err
		},
	},
	{
		name: "delete a group", method: http.MethodDelete, address: "/orgs/acme/actions/runner-groups/3",
		route: "/orgs/{organization}/actions/runner-groups/{group}",
		call: func(ctx context.Context, c *rest.Client) (string, error) {
			return "", c.DeleteGroup(ctx, "acme", 3)
		},
	},
}

func TestEachCallAsksForOneThing(t *testing.T) {
	for _, one := range calls {
		t.Run(one.name, func(t *testing.T) {
			var asked []string
			c := github(t, rest.Fixed("a-token"), func(w http.ResponseWriter, r *http.Request) {
				sent, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				asked = append(asked, r.Method+" https://"+r.Host+r.URL.RequestURI()+" "+string(sent))
				if token, version := r.Header.Get("Authorization"), r.Header.Get("X-GitHub-Api-Version"); token != "Bearer a-token" || version != "2022-11-28" {
					t.Errorf("it came with %q, for the version %q", token, version)
				}
				fmt.Fprint(w, one.answer)
			})
			got, err := one.call(t.Context(), c)
			if err != nil || got != one.gives {
				t.Errorf("it gave %q, %v; want %q", got, err, one.gives)
			}
			if want := one.method + " https://api.github.com" + one.address + " " + one.sent; len(asked) != 1 || asked[0] != want {
				t.Errorf("it asked %q; want %q", asked, want)
			}
		})
	}
}

// A refusal is known by its status. Its text says which call it was, and
// nothing of whose repository it is or of what GitHub wrote.
func TestARefusalHasItsStatus(t *testing.T) {
	for _, one := range calls {
		t.Run(one.name, func(t *testing.T) {
			_, err := one.call(t.Context(), answering(t, http.StatusForbidden, `{"message":"acme/app is not yours"}`))
			refusal, ok := errors.AsType[*rest.StatusError](err)
			if !ok || *refusal != (rest.StatusError{Method: one.method, Route: one.route, Status: http.StatusForbidden}) {
				t.Fatalf("a 403 came as %#v", err)
			}
			if want := one.method + " " + one.route + ": GitHub answered 403 Forbidden"; err.Error() != want {
				t.Errorf("it says %q; want %q", err, want)
			}
		})
	}
}

// network is what a client sends its requests through.
type network func(*http.Request) (*http.Response, error)

func (n network) RoundTrip(r *http.Request) (*http.Response, error) { return n(r) }

func through(n network) *rest.Client {
	return rest.New(rest.Fixed("a-token"), &http.Client{Transport: n})
}

// A call that got no answer has no status, and its text has no name either.
func TestALostCallNamesNoRepository(t *testing.T) {
	lost := errors.New("the network is down")
	for _, one := range calls {
		t.Run(one.name, func(t *testing.T) {
			_, err := one.call(t.Context(), through(func(*http.Request) (*http.Response, error) { return nil, lost }))
			if !errors.Is(err, lost) {
				t.Fatalf("the error is %v; want the one of the network", err)
			}
			if want := one.method + " " + one.route + ": the network is down"; err.Error() != want {
				t.Errorf("it says %q; want %q", err, want)
			}
		})
	}
}

// GitHub sends a call for a repository that changed its name to another address. One that cannot
// be read or that is not of its API has no place in an error, since it may have that name.
func TestAnotherAddressIsFollowedAndNeverNamed(t *testing.T) {
	for to, followed := range map[string]bool{
		"https://api.github.com/repositories/7/actions/runs/42":     true,
		"/repositories/7/actions/runs/42":                           true,
		"https://api.github.com/repos/acme/new/%zz":                 false,
		"https://acme.invalid/repositories/7/actions/runs/42":       false,
		"http://api.github.com/repositories/7/actions/runs/42?acme": false,
	} {
		t.Run(to, func(t *testing.T) {
			c := github(t, rest.Fixed("a-token"), func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/repositories/7/actions/runs/42" && r.Host == "api.github.com" && r.TLS != nil {
					fmt.Fprint(w, `{"status":"queued"}`)
					return
				}
				w.Header().Set("Location", to)
				w.WriteHeader(http.StatusMovedPermanently)
			})
			now, err := c.Run(t.Context(), repository, run)
			if followed {
				if err != nil || now.Status != "queued" {
					t.Errorf("it gave %+v, %v", now, err)
				}
				return
			}
			if want := "GET /repos/{repository}/actions/runs/{run}: GitHub answered 301 Moved Permanently"; err == nil || err.Error() != want {
				t.Errorf("it gave %v; want %q", err, want)
			}
		})
	}
}

func TestAnAnswerThatCannotBeReadIsAnError(t *testing.T) {
	for name, body := range map[string]string{
		"a page":   "<title>Unicorn!</title>",
		"cut half": `{"status":"comp`,
		"nothing":  "",
		"too long": `{"status":"completed","padding":"` + strings.Repeat("x", 1<<20) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if now, err := answering(t, http.StatusOK, body).Run(t.Context(), repository, run); err == nil {
				t.Errorf("it was read as %+v", now)
			}
		})
	}
}

// body is that of an answer, read by a function.
type body func([]byte) (int, error)

func (b body) Read(p []byte) (int, error) { return b(p) }

// A call that GitHub never answers, or whose answer never ends, takes thirty
// seconds, whatever time its caller has. The end of the time may reach whoever
// reads as a connection that broke, and it is told as what it is.
func TestASilentGitHubIsGivenUp(t *testing.T) {
	for name, silent := range map[string]network{
		"no answer": func(r *http.Request) (*http.Response, error) {
			<-r.Context().Done()
			return nil, r.Context().Err()
		},
		"an answer that does not end": func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body(func([]byte) (int, error) {
				<-r.Context().Done()
				return 0, io.ErrUnexpectedEOF
			}))}, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, stop := context.WithTimeout(t.Context(), time.Hour)
				defer stop()
				start := time.Now()
				_, err := through(silent).Run(ctx, repository, run)
				if took := time.Since(start); took != 30*time.Second || !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("after %s it gave %v; want the end of its time after 30s", took, err)
				}
			})
		})
	}
}

// A token ends, so each call asks for one. With none, nothing is sent.
func TestEachCallAsksForItsToken(t *testing.T) {
	var came []string
	given, none := 0, errors.New("the key is not one")
	c := github(t, func(context.Context) (secret.Text, error) {
		if given++; given == 3 {
			return secret.Text{}, none
		}
		return secret.Hide(fmt.Sprintf("token-%d", given)), nil
	}, func(w http.ResponseWriter, r *http.Request) {
		came = append(came, r.Header.Get("Authorization"))
		fmt.Fprint(w, `{}`)
	})
	for range 2 {
		if _, err := c.Run(t.Context(), repository, run); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Run(t.Context(), repository, run); !errors.Is(err, none) {
		t.Errorf("with no token the error is %v", err)
	}
	if got := strings.Join(came, ", "); got != "Bearer token-1, Bearer token-2" {
		t.Errorf("GitHub got %s", got)
	}
}
