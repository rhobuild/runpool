// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package live is the real GitHub as a place where questions are asked: the
// organization where an App is installed for it.
//
// An error of it may hold what is private, since the client of the scale sets
// writes addresses in its own. Whoever tells one in public gives it to Public first.
package live

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// Config is what a program gives to have a Place.
type Config struct {
	// App signs for the App of GitHub, whose key stays with it.
	App scaleset.JWTProvider
	// Transport carries the requests. With none they go by the network.
	Transport http.RoundTripper
}

// Place is the test organization of one App.
type Place struct {
	config       Config
	installation int64
	names        map[place.Address]string // as GitHub's addresses have them
	numbers      map[place.Address]int64  // of the repositories

	github *rest.Client
	pace   pace

	mu   sync.Mutex
	owed [kinds][]func(context.Context) error
	left map[int64]int                      // the jobs of each run, until it was cancelled or all were seen to end
	read map[place.Address]bool             // where a runner was read, so the App may do it
	own  map[place.Address]*scaleset.Client // by which this place makes and removes
}

var _ place.Place = (*Place)(nil)

// New finds the organization of the App and its repositories. It refuses one
// that has another workflow than this package, or another action for it.
func New(ctx context.Context, c Config) (*Place, error) {
	h := &http.Client{Transport: c.Transport}
	app := rest.NewApp(func(ctx context.Context) (secret.Text, error) {
		signed, err := c.App.Token(ctx)
		return secret.Hide(signed), err
	}, h)
	p := &Place{config: c, github: rest.New(app.Token, h), pace: pace{ahead: make(chan struct{}, 1)},
		left: map[int64]int{}, read: map[place.Address]bool{}, own: map[place.Address]*scaleset.Client{}}
	var here rest.Installation
	err := p.pace.ask(ctx, func() (err error) { here, err = app.Installation(ctx); return err })
	if err != nil {
		return nil, err
	}
	p.installation = here.ID
	if p.names, p.numbers, err = addresses(here); err != nil {
		return nil, err
	}
	for at := range p.numbers {
		for _, one := range installed {
			var got string
			err := p.pace.ask(ctx, func() (err error) { got, err = p.github.Digest(ctx, p.repository(at), one.path); return err })
			if err != nil {
				return nil, fmt.Errorf("%s of %s: %w", one.path, at, err)
			}
			if want := sha256.Sum256(one.text); got != hex.EncodeToString(want[:]) {
				return nil, fmt.Errorf("%s has another %s than this program", at, one.path)
			}
		}
	}
	return p, nil
}

// addresses knows each repository by the letter that ends its name. The order of
// the names would say the same until another repository enters, and then would
// give a wrong one in silence. A trial of a change of name may have left its
// ending behind.
func addresses(here rest.Installation) (map[place.Address]string, map[place.Address]int64, error) {
	names := map[place.Address]string{place.Organization: here.Account}
	numbers := map[place.Address]int64{}
	for name, number := range here.Repositories {
		for ending, at := range map[string]place.Address{"-a": place.RepositoryA, "-b": place.RepositoryB, "-c": place.RepositoryC} {
			if strings.HasSuffix(strings.TrimSuffix(string(name), "-renamed"), ending) {
				names[at], numbers[at] = string(name), number
			}
		}
	}
	if len(numbers) != 3 || len(here.Repositories) != 3 {
		return nil, nil, fmt.Errorf("the App reaches %d repositories; it has to reach three, whose names end in -a, -b and -c", len(here.Repositories))
	}
	return names, numbers, nil
}

func (p *Place) repository(at place.Address) rest.Repository { return rest.Repository(p.names[at]) }

// Target is an address as a controller names it: its URL and the number of the
// installation of the App. Neither goes to a public log.
func (p *Place) Target(at place.Address) (url string, installation int64) {
	return "https://github.com/" + p.names[at], p.installation
}

// query is what follows the path of an address. The client of the scale sets leaves
// it out of its errors, and a connection that fails tells it all the same.
var query = regexp.MustCompile(`(https?://[^\s"?]*)\?[^\s"]*`)

// Public takes the names of the organization and of its repositories out of a
// text, and leaves in their place what each one is. Of an address it leaves no
// query, which is GitHub's and may hold anything.
func (p *Place) Public(text string) string {
	text = query.ReplaceAllString(text, "$1")
	// The name of a repository begins with that of the organization, and may come
	// without it.
	for _, at := range []place.Address{place.RepositoryA, place.RepositoryB, place.RepositoryC, place.Organization} {
		for _, name := range []string{p.names[at], path.Base(p.names[at])} {
			text = strings.ReplaceAll(text, name, "("+string(at)+")")
		}
	}
	return text
}

// Client is a place.Place's.
func (p *Place) Client(at place.Address) (*scaleset.Client, error) {
	var options []scaleset.HTTPOption
	if p.config.Transport != nil {
		h := scaleset.NewHTTPClient(scaleset.HTTPClientConfig{})
		h.Transport = p.config.Transport
		options = append(options, scaleset.WithHTTPClient(h))
	}
	url, installation := p.Target(at)
	return scaleset.NewClientWithJWTProvider(scaleset.ClientWithJWTProviderConfig{
		GitHubConfigURL: url,
		InstallationID:  installation,
		SystemInfo:      scaleset.SystemInfo{System: "runpool", Subsystem: "measure"},
	}, p.config.App, options...)
}

// maker is the one client of an address by which this place makes and removes what is
// there. A new one begins with three requests of the App, and a round may have four sets.
func (p *Place) maker(at place.Address) (*scaleset.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.own[at] == nil {
		client, err := p.Client(at)
		if err != nil {
			return nil, err
		}
		p.own[at] = client
	}
	return p.own[at], nil
}

// Set is a place.Place's.
func (p *Place) Set(ctx context.Context, at place.Address, asked place.Set) (*scaleset.RunnerScaleSet, error) {
	client, err := p.maker(at)
	if err != nil {
		return nil, err
	}
	if asked.Group == 0 {
		group, err := client.GetRunnerGroupByName(ctx, scaleset.DefaultRunnerGroup)
		if err != nil {
			return nil, err
		}
		asked.Group = group.ID
	}
	var labels []scaleset.Label
	for _, name := range asked.Labels {
		labels = append(labels, scaleset.Label{Name: name})
	}
	set, err := client.CreateRunnerScaleSet(ctx, &scaleset.RunnerScaleSet{
		Name: asked.Name, RunnerGroupID: asked.Group, Labels: labels,
		RunnerSetting: scaleset.RunnerSetting{DisableUpdate: true},
	})
	if err != nil {
		return nil, place.Refused(err)
	}
	p.owe(aSet, func(ctx context.Context) error { return unlessGone(client.DeleteRunnerScaleSet(ctx, set.ID)) })
	if !set.RunnerSetting.DisableUpdate {
		return nil, errors.New("GitHub made a scale set whose runners update themselves")
	}
	return set, nil
}

// Sets is a place.Place's.
func (p *Place) Sets(ctx context.Context, at place.Address) ([]scaleset.RunnerScaleSet, error) {
	client, err := p.maker(at)
	if err != nil {
		return nil, err
	}
	groups, err := p.groups(ctx, at, client)
	if err != nil {
		return nil, err
	}
	var all []scaleset.RunnerScaleSet
	for _, group := range groups {
		there, err := client.ListRunnerScaleSets(ctx, int(group))
		if err != nil {
			return nil, err
		}
		all = append(all, there...)
	}
	return all, nil
}

// groups gives the number of each group of an address. A repository has the default one alone.
func (p *Place) groups(ctx context.Context, at place.Address, client *scaleset.Client) (all []int64, err error) {
	if at == place.Organization {
		err = p.pace.ask(ctx, func() (err error) { all, err = p.github.Groups(ctx, p.names[at]); return err })
		return all, err
	}
	only, err := client.GetRunnerGroupByName(ctx, scaleset.DefaultRunnerGroup)
	if err != nil {
		return nil, err
	}
	return []int64{int64(only.ID)}, nil
}

// Runner is a place.Place's.
func (p *Place) Runner(ctx context.Context, at place.Address, set int, name string) (*scaleset.RunnerReference, error) {
	client, err := p.maker(at)
	if err != nil {
		return nil, err
	}
	made, err := client.GenerateJitRunnerConfig(ctx, &scaleset.RunnerScaleSetJitRunnerSetting{Name: name, WorkFolder: "_work"}, set)
	if err != nil {
		return nil, place.Refused(err)
	}
	if made.Runner == nil {
		return nil, errors.New("GitHub registered a runner and did not say which")
	}
	number := int64(made.Runner.ID)
	p.owe(aRunner, func(ctx context.Context) error { return unlessGone(client.RemoveRunner(ctx, number)) })
	return client.GetRunnerByName(ctx, name)
}

// Group is a place.Place's.
func (p *Place) Group(ctx context.Context, name string, repositories ...place.Address) (place.Group, error) {
	var asked, served []int64
	for _, at := range repositories {
		asked = append(asked, p.numbers[at])
	}
	organization := p.names[place.Organization]
	var number int64
	err := p.pace.ask(ctx, func() (err error) { number, err = p.github.NewGroup(ctx, organization, name, asked); return err })
	if err != nil {
		return place.Group{}, err
	}
	p.owe(aGroup, func(ctx context.Context) error {
		return unlessGone(p.pace.ask(ctx, func() error { return p.github.DeleteGroup(ctx, organization, number) }))
	})
	err = p.pace.ask(ctx, func() (err error) { served, err = p.github.GroupRepositories(ctx, organization, number); return err })
	if err != nil {
		return place.Group{}, err
	}
	made := place.Group{Name: name, Number: int(number)}
	for _, at := range slices.Sorted(maps.Keys(p.numbers)) {
		if slices.Contains(served, p.numbers[at]) {
			made.Repositories = append(made.Repositories, at)
		}
	}
	if len(made.Repositories) != len(served) {
		return place.Group{}, errors.New("the group serves a repository that the App does not reach")
	}
	return made, nil
}

// Listed is a place.Place's.
func (p *Place) Listed(ctx context.Context, at place.Address, runner int) (place.Listing, error) {
	scope := rest.OfRepository(p.repository(at))
	if at == place.Organization {
		scope = rest.OfOrganization(p.names[at])
	}
	var now rest.Runner
	err := p.pace.ask(ctx, func() (err error) { now, err = p.github.Runner(ctx, scope, int64(runner)); return err })
	p.mu.Lock()
	defer p.mu.Unlock()
	// GitHub answers the same for a runner that is gone and for one that the App
	// may not read, so it is gone only where another one was read before.
	if rest.Answered(err, http.StatusNotFound) && p.read[at] {
		return place.Listing{Gone: true}, nil
	}
	if err != nil {
		return place.Listing{}, err
	}
	p.read[at] = true
	if now.Status != "online" && now.Status != "offline" {
		return place.Listing{}, fmt.Errorf("a runner stands in a way that is not known: %s", now.Status)
	}
	return place.Listing{Online: now.Status == "online", Busy: now.Busy}, nil
}
