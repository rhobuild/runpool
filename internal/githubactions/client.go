// Package githubactions is the GitHub Actions provider adapter: it
// wraps the actions/scaleset upstream API into typed scale-set
// operations with explicit not-found results, and message sessions that
// normalize the broker's two admission shapes into one. Everything
// GitHub-specific — scale sets, runner groups, JIT runners, request ids
// — lives here and in its contract tests; the rest of the controller
// sees provider-neutral assignments. Capacity policy belongs to the
// allocator; this package only announces what it is told.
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
// show it, and a credential that is empty or incomplete, or whose private key is none.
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
		c.app, err = newInstallation(scaleset.GitHubAppAuth{
			ClientID:       app.ClientID,
			InstallationID: app.InstallationID,
			PrivateKey:     app.PrivateKey.Reveal(),
		})
		if err == nil {
			c.c, err = scaleset.NewClientWithJWTProvider(scaleset.ClientWithJWTProviderConfig{
				GitHubConfigURL: at.URL,
				InstallationID:  app.InstallationID,
				SystemInfo:      info,
			}, c.app.signer, options...)
		}
	} else {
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

// ScaleSet is one upstream scale set this instance created or adopted.
type ScaleSet struct {
	ID        int
	Name      string
	GroupID   int
	GroupName string
	// Adopted reports that the set existed before this call — the
	// restart path, where creating a duplicate would strand the
	// original and its queued work.
	Adopted bool
	// DisableUpdate reports whether the set forbids runner self-update,
	// as the provider holds it - read back on adoption, and from the
	// create response on creation, so the caller always sees what the
	// provider recorded rather than what was asked for.
	DisableUpdate bool
}

// ScaleSetByName returns the current remote scale set without creating one.
// The boolean distinguishes an absent set from a failed lookup.
func (c *Client) ScaleSetByName(ctx context.Context, groupName, name string) (ScaleSet, bool, error) {
	group, err := c.group(ctx, groupName)
	if err != nil {
		return ScaleSet{}, false, err
	}
	set, err := ask(ctx, fmt.Sprintf("find scale set %q", name), repeating, func(ctx context.Context) (*scaleset.RunnerScaleSet, error) {
		return known(c.c.GetRunnerScaleSet(ctx, group.ID, name))
	})
	if err != nil {
		return ScaleSet{}, false, err
	}
	if set == nil {
		return ScaleSet{Name: name, GroupID: group.ID, GroupName: group.Name}, false, nil
	}
	return ScaleSet{
		ID: set.ID, Name: name, GroupID: group.ID, GroupName: group.Name,
		DisableUpdate: set.RunnerSetting.DisableUpdate,
	}, true, nil
}

// known refuses a scale set with no id, of which nothing more can be asked. A set
// that is not there is nil.
func known(set *scaleset.RunnerScaleSet, err error) (*scaleset.RunnerScaleSet, error) {
	if err == nil && set != nil && set.ID == 0 {
		return nil, lacking("id")
	}
	return set, err
}

// RunnerGroupID resolves a runner group by name (empty means Default).
// It creates nothing, so the doctor can prove a credential reaches its
// target before any scale set exists.
func (c *Client) RunnerGroupID(ctx context.Context, groupName string) (int, error) {
	group, err := c.group(ctx, groupName)
	if err != nil {
		return 0, err
	}
	return group.ID, nil
}

func (c *Client) group(ctx context.Context, name string) (*scaleset.RunnerGroup, error) {
	if name == "" {
		name = scaleset.DefaultRunnerGroup
	}
	return ask(ctx, fmt.Sprintf("find runner group %q", name), repeating, func(ctx context.Context) (*scaleset.RunnerGroup, error) {
		group, err := c.c.GetRunnerGroupByName(ctx, name)
		if err == nil && group.ID == 0 {
			return nil, lacking("id")
		}
		return group, err
	})
}

// EnsureScaleSet resolves the runner group (empty means Default) and
// returns the scale set for this binding, creating it when absent.
//
// knownID is the GitHub id this instance previously recorded for the
// binding, or zero when it has never created one. A set that already
// exists under the requested name is adopted only when its id matches
// that record: name equality is not ownership, and adopting a
// stranger's set would route work through it and later delete it.
// intended says an earlier pass recorded that it was about to create
// this exact name. It is what separates a set this instance created and
// failed to write down from a set that was simply already there: without
// it the first is indistinguishable from the second and the binding can
// never serve again.
//
// recordIntent writes that record, and is called only once the name is
// known to be free. Recording it any earlier would have a pass that is
// about to be refused leave behind the very evidence that tells a
// refusal from a crash, and the next pass would adopt the stranger this
// one declined.
func (c *Client) EnsureScaleSet(ctx context.Context, groupName, name string, knownID int, intended bool, recordIntent func() error) (ScaleSet, error) {
	existing, found, err := c.ScaleSetByName(ctx, groupName, name)
	if err != nil {
		return ScaleSet{}, err
	}
	if found {
		if knownID == 0 && !intended {
			return ScaleSet{}, fmt.Errorf(
				"scale set %q already exists in runner group %q (id %d) and this instance has no record of creating it; "+
					"choose another scaleSetName or remove the existing set",
				name, existing.GroupName, existing.ID)
		}
		if knownID != 0 && existing.ID != knownID {
			return ScaleSet{}, fmt.Errorf(
				"scale set %q in runner group %q has id %d but this instance recorded id %d; refusing to adopt a different set",
				name, existing.GroupName, existing.ID, knownID)
		}
		// The setting below is a property of the set, not of creating
		// one, so adoption asserts it too: a set this instance created
		// under an earlier build carries whatever that build asked for,
		// and every start after the first takes this branch. Only when it
		// is wrong, though — the read above already carries the answer,
		// and an unconditional write would put every restart's startup at
		// the mercy of one PATCH the healthy path never needed.
		if !existing.DisableUpdate {
			updated, err := ask(ctx, fmt.Sprintf("forbid runner self-update on scale set %q", name), repeating, func(ctx context.Context) (*scaleset.RunnerScaleSet, error) {
				return known(c.c.UpdateRunnerScaleSet(ctx, existing.ID, &scaleset.RunnerScaleSet{
					RunnerSetting: scaleset.RunnerSetting{DisableUpdate: true},
				}))
			})
			if err != nil {
				return ScaleSet{}, err
			}
			// The provider's answer is the only in-band evidence the
			// setting took; this endpoint is an undocumented preview, and
			// a 200 that ignored the field would otherwise read as done.
			if !updated.RunnerSetting.DisableUpdate {
				return ScaleSet{}, fmt.Errorf(
					"scale set %q still permits runner self-update after the update was accepted", name)
			}
			existing.DisableUpdate = true
		}
		existing.Adopted = true
		return existing, nil
	}
	// The name is free, so this is the moment the intention becomes true:
	// written down before the set exists, and only for a name nothing else
	// holds. The create below is the step that can be lost, and this is
	// what makes losing it recoverable.
	if err := recordIntent(); err != nil {
		return ScaleSet{}, fmt.Errorf("record the intention to create scale set %q: %w", name, err)
	}
	// DisableUpdate is what keeps the runner inside the image it was
	// built from. Left unset, the scale set tells a runner to upgrade
	// itself before taking work — which either replaces the binary the
	// capsule image pins by digest, or, under the restricted network
	// profile, is refused by the egress policy and fails the runner
	// before the job begins. Neither is a thing to discover at runtime.
	wanted := &scaleset.RunnerScaleSet{
		Name:          name,
		RunnerGroupID: existing.GroupID,
		RunnerSetting: scaleset.RunnerSetting{DisableUpdate: true},
	}
	created, err := ask(ctx, fmt.Sprintf("create scale set %q", name), creating, func(ctx context.Context) (*scaleset.RunnerScaleSet, error) {
		return known(c.c.CreateRunnerScaleSet(ctx, wanted))
	})
	if err != nil {
		return ScaleSet{}, err
	}
	// The same proof the adoption branch demands, for the same reason:
	// this is an undocumented preview endpoint, and a 200 that ignored
	// the field would run this instance's whole first lifetime with
	// self-update permitted - the one thing the setting exists to stop.
	if !created.RunnerSetting.DisableUpdate {
		return ScaleSet{}, fmt.Errorf(
			"scale set %q was created permitting runner self-update despite asking otherwise", name)
	}
	return ScaleSet{
		ID: created.ID, Name: name, GroupID: existing.GroupID, GroupName: existing.GroupName,
		DisableUpdate: true,
	}, nil
}

func (c *Client) DeleteScaleSet(ctx context.Context, id int) error {
	return tell(ctx, fmt.Sprintf("delete scale set %d", id), func(ctx context.Context) error {
		return c.c.DeleteRunnerScaleSet(ctx, id)
	})
}

// JITConfig registers an ephemeral runner that has not started yet.
// Encoded is a one-shot secret: hand it to the runner process and drop
// it — it is never logged or persisted.
type JITConfig struct {
	RunnerID   int
	RunnerName string
	Encoded    secret.Text
}

// NewRunner registers a runner with one request. After an error there may be a runner
// of that name all the same, with a credential that nobody has.
func (c *Client) NewRunner(ctx context.Context, scaleSetID int, name, workFolder string) (JITConfig, error) {
	return c.runner(ctx, creating, scaleSetID, name, workFolder)
}

// GenerateJITConfig is NewRunner for a caller that gives the job up after a few
// errors, so what fails for a moment is asked again here. GitHub gives no second
// runner of a name.
func (c *Client) GenerateJITConfig(ctx context.Context, scaleSetID int, runnerName, workFolder string) (JITConfig, error) {
	return c.runner(ctx, repeating, scaleSetID, runnerName, workFolder)
}

func (c *Client) runner(ctx context.Context, how way, scaleSetID int, name, workFolder string) (JITConfig, error) {
	return ask(ctx, fmt.Sprintf("register runner %q", name), how, func(ctx context.Context) (JITConfig, error) {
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
		return JITConfig{RunnerID: jit.Runner.ID, RunnerName: jit.Runner.Name, Encoded: secret.Hide(jit.EncodedJITConfig)}, nil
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
