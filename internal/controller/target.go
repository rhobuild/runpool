// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"

	"github.com/rhobuild/runpool/v2/internal/controller/account"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
)

// Targets is where the scale sets of the configuration are, for internal/scalesets.
type Targets struct{ Accounts *account.Accounts }

// At is GitHub of scalesets.Parts. It asks GitHub for nothing.
func (t Targets) At(ctx context.Context, credential, url string) (scalesets.GitHub, error) {
	if _, err := t.Accounts.Client(ctx, credential, url); err != nil {
		return nil, err
	}
	return target{asker{t.Accounts, credential, url}}, nil
}

// Addresses are those of a configuration, for whoever asks GitHub there as a controller does and may change
// nothing.
type Addresses struct {
	Entries []scalesets.Entry // each with the profiles that it offers
	// Read gives who reads at one of them, by its credential.
	Read func(ctx context.Context, at scalesets.Entry) (scalesets.Reader, error)
	// Find looks for a scale set that is to go, by each credential by which a controller would.
	Find  func(ctx context.Context, of scalesets.Row) (scalesets.Found, error)
	Leave func() // closes what the two opened
}

// Addresses gives those of these parts.
func (p Parts) Addresses() Addresses {
	accounts := account.New(p.File.Credentials, "doctor", p.Via, p.Log)
	at, all := Targets{accounts}.At, entries(p.File)
	as := scalesets.Parts{GitHub: at, Hold: accounts.Hold}
	return Addresses{all, func(ctx context.Context, at scalesets.Entry) (scalesets.Reader, error) {
		return as.Reader(ctx, at.Credential, at.Address.URL)
	}, scalesets.NewRemover(all, at, accounts.Hold).Find, accounts.Close}
}

// target is one address, by one credential.
type target struct{ by asker }

func (t target) TargetGitHubID(ctx context.Context) (githubID int64, err error) {
	err = t.ask(ctx, func(c *githubactions.Client) error {
		at, err := c.Address(ctx)
		githubID = at.Number
		return err
	})
	return githubID, err
}

func (t target) Groups(ctx context.Context) (all []scalesets.RunnerGroup, err error) {
	err = t.ask(ctx, func(c *githubactions.Client) error {
		groups, err := c.Groups(ctx)
		for _, g := range groups {
			all = append(all, scalesets.RunnerGroup{GitHubID: g.ID, Name: g.Name, Default: g.Default, Public: g.Public})
		}
		return err
	})
	return all, err
}

func (t target) MakeSet(ctx context.Context, runnerGroupGitHubID int, name string, labels []string) (made scalesets.Set, err error) {
	err = t.ask(ctx, func(c *githubactions.Client) error {
		set, err := c.MakeSet(ctx, runnerGroupGitHubID, name, labels)
		made = setOf(set)
		return err
	})
	return made, err
}

func (t target) SetNamed(ctx context.Context, runnerGroupGitHubID int, name string) (has scalesets.Set, found bool, err error) {
	err = t.ask(ctx, func(c *githubactions.Client) error {
		set, is, err := c.SetNamed(ctx, runnerGroupGitHubID, name)
		has, found = setOf(set), is
		return err
	})
	return has, found, err
}

func (t target) SetByID(ctx context.Context, githubID int) (has scalesets.Set, found bool, err error) {
	err = t.ask(ctx, func(c *githubactions.Client) error {
		set, is, err := c.SetByID(ctx, githubID)
		has, found = setOf(set), is
		return err
	})
	return has, found, err
}

// DeleteSet asks for the set when GitHub says that it is not there: the client sends a deletion
// again whose answer was lost, and GitHub says the same of a target that the credential may not
// see. When that has no answer it is what failed, since nobody knows whether the set is there.
func (t target) DeleteSet(ctx context.Context, githubID int) error {
	return t.ask(ctx, func(c *githubactions.Client) error {
		err := c.DeleteScaleSet(ctx, githubID)
		if !errors.Is(err, githubactions.ErrNotFound) {
			return err
		}
		_, found, untold := c.SetByID(ctx, githubID)
		if untold != nil {
			return fmt.Errorf("the deletion said: %s; and then: %w", err.Error(), untold)
		}
		if found {
			return err
		}
		return nil
	})
}

func (t target) ask(ctx context.Context, do func(*githubactions.Client) error) error {
	return failure(t.by.ask(ctx, do))
}

func setOf(s githubactions.Set) scalesets.Set {
	return scalesets.Set{GitHubID: s.ID, RunnerGroupGitHubID: s.Group, Name: s.Name, Labels: s.Labels, Updates: s.Updates}
}

// failure gives an error the status of the answer that it is of, or zero when none came. Any other
// error stays as it is, also when the client broke over an answer: with a status the server would
// be taken for silent, or the credential for refused.
func failure(err error) error {
	e, is := errors.AsType[*githubactions.Error](err)
	if !is || errors.Is(e, githubactions.ErrBroken) || e.Status == 0 && !errors.Is(e, githubactions.ErrNoAnswer) {
		return err
	}
	return &scalesets.Failure{Status: e.Status, Request: e.Request, Err: err}
}
