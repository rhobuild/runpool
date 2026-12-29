// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package githubactions is GitHub Actions as Runpool needs it: the runner groups, the
// scale sets and the runners of one target, and the session by which a scale set hears of
// its jobs. What GitHub says, and what fails, comes out as a type of this package, so
// nobody else reads one of the client below. It decides nothing: which sets and runners
// there are, and for how many jobs there is room, is told to it.
package githubactions

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/internal/version"
)

type ClientConfig struct {
	// ConfigURL is the canonical target URL, at any scope a target
	// takes: repository, organization or enterprise.
	ConfigURL string
	// Credential is the resolved secret this client authenticates with. A
	// token authenticates as the person who minted it; an App installation
	// authenticates as itself, and the upstream client mints and refreshes
	// its installation token from the key.
	//
	// The domain's own type rather than one of this package's: every
	// caller that builds a client has one of these already, and a shape
	// declared here would be a translation each of them had to remember.
	Credential credential.Secret
	// Subsystem names the part of Runpool that calls, for GitHub, which
	// is also told the version and the commit of the program.
	Subsystem string
	// Transport carries the requests. Nil is the one of the upstream
	// client, which reaches the network by the proxy of the environment.
	Transport http.RoundTripper
}

// Client wraps one upstream client for one GitHub target.
type Client struct {
	c    *scaleset.Client
	http *http.Client
	at   address.Address
	// The REST calls of api.go go with one of the two, and say who calls by agent.
	token secret.Text
	app   *installation
	agent string
}

// Close ends the connections that wait for a next request.
func (c *Client) Close() { c.http.CloseIdleConnections() }

// caller is what GitHub is told of who calls it.
func caller(program version.Info, subsystem string) scaleset.SystemInfo {
	return scaleset.SystemInfo{
		System:    "runpool",
		Version:   program.Version,
		CommitSHA: program.Commit,
		Subsystem: subsystem,
	}
}

// NewClient asks GitHub nothing. It refuses an address that names no target, and then does not
// show it, and a credential that Check refuses.
func NewClient(cfg ClientConfig) (*Client, error) {
	at, err := address.Parse(cfg.ConfigURL)
	if err != nil {
		return nil, &Error{Op: "make a client", Words: "the address of the target: " + err.Error(), kind: ErrFailed}
	}
	info := caller(version.Read(), cfg.Subsystem)
	httpClient := scaleset.NewHTTPClient(scaleset.HTTPClientConfig{})
	if cfg.Transport != nil {
		httpClient.Transport = cfg.Transport
	}
	httpClient.Transport = observed{next: httpClient.Transport}
	// What fails is told by our errors alone, whatever a version of the client
	// logs by default.
	options := []scaleset.HTTPOption{scaleset.WithHTTPClient(httpClient), scaleset.WithLogger(slog.New(slog.DiscardHandler))}
	c := &Client{http: httpClient, at: at, token: cfg.Credential.Token,
		agent: fmt.Sprintf("%s/%s (%s; %s)", info.System, info.Version, info.CommitSHA, info.Subsystem)}
	if app := cfg.Credential.App; app != nil {
		// The upstream client signs with the same key and gets a token of its own, which it
		// renews before its end and shows nobody.
		if c.app, err = newInstallation(app); err == nil {
			c.c, err = scaleset.NewClientWithJWTProvider(scaleset.ClientWithJWTProviderConfig{
				GitHubConfigURL: at.URL,
				InstallationID:  app.InstallationID,
				SystemInfo:      info,
			}, c.app.signer, options...)
		}
	} else if err = sendable(cfg.Credential.Token); err == nil {
		c.c, err = scaleset.NewClientWithPersonalAccessToken(scaleset.NewClientWithPersonalAccessTokenConfig{
			GitHubConfigURL:     at.URL,
			PersonalAccessToken: cfg.Credential.Token.Reveal(),
			SystemInfo:          info,
		}, options...)
	}
	if err != nil {
		return nil, &Error{Op: "make a client for " + at.URL, Words: words(err.Error(), ""), kind: ErrRefused}
	}
	return c, nil
}

func (c *Client) DeleteScaleSet(ctx context.Context, id int) error {
	return tell(ctx, fmt.Sprintf("delete scale set %d", id), func(ctx context.Context) error {
		return c.c.DeleteRunnerScaleSet(ctx, id)
	})
}

// JITConfig is what a runner that was registered starts with, once. Encoded is its
// credential: it goes to the program of the runner, and into no log and no store.
type JITConfig struct {
	RunnerID int
	Encoded  secret.Text
}

// NewRunner registers a runner with one request. After an error there may be a runner
// of that name all the same, with a credential that nobody has.
func (c *Client) NewRunner(ctx context.Context, scaleSetID int, name, workFolder string) (JITConfig, error) {
	return ask(ctx, fmt.Sprintf("register runner %q", name), creating, func(ctx context.Context) (JITConfig, error) {
		jit, err := c.c.GenerateJitRunnerConfig(ctx, &scaleset.RunnerScaleSetJitRunnerSetting{
			Name:       name,
			WorkFolder: workFolder,
		}, scaleSetID)
		if err != nil {
			return JITConfig{}, err
		}
		if jit.Runner == nil || jit.Runner.ID == 0 || jit.EncodedJITConfig == "" {
			return JITConfig{}, lacking("runner, or no credential for it")
		}
		return JITConfig{RunnerID: jit.Runner.ID, Encoded: secret.Hide(jit.EncodedJITConfig)}, nil
	})
}

// RunnerNamed gives the number of a runner by its name, and says whether there is one.
// It is how the runner is found whose registration had no answer.
func (c *Client) RunnerNamed(ctx context.Context, name string) (id int, found bool, err error) {
	runner, err := c.registered(ctx, name)
	if err != nil || runner == nil {
		return 0, false, err
	}
	return runner.ID, true, nil
}

// registered is the runner of a name as the Actions service has it, or nil when it has none.
func (c *Client) registered(ctx context.Context, name string) (*scaleset.RunnerReference, error) {
	return ask(ctx, fmt.Sprintf("find runner %q", name), repeating, func(ctx context.Context) (*scaleset.RunnerReference, error) {
		runner, err := c.c.GetRunnerByName(ctx, name)
		if err == nil && runner != nil && runner.ID == 0 {
			return nil, lacking("id")
		}
		return runner, err
	})
}

// RemoveRunner deregisters a runner, including one that never started, which is
// how a runner that was generated and not launched is cleaned. ErrRunnerNotFound
// and ErrJobStillRunning are opposite outcomes of it: the first is the cleanup
// done, and the second a registration that is left.
func (c *Client) RemoveRunner(ctx context.Context, id int) error {
	return tell(ctx, fmt.Sprintf("remove runner %d", id), func(ctx context.Context) error {
		return c.c.RemoveRunner(ctx, int64(id))
	})
}
