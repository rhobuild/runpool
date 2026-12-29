// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"fmt"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/address"
)

// Address is what GitHub says of the address of a client.
type Address struct {
	// Number is GitHub's own, which stays when the address gets another name. It is 0 for
	// an enterprise, whose number is not read.
	Number int64
	// Public says that it is a repository that everybody reads. An organization and an
	// enterprise are never Public: each of their groups says whether it is.
	Public bool
}

// Group is a runner group of the address of a client.
type Group struct {
	ID   int
	Name string
	// Default is the one that every address has.
	Default bool
	// Public says that it is open to public repositories.
	Public bool
	// Chosen says that it is open to chosen repositories alone, which are those of Admitted.
	// An enterprise chooses organizations, so none of its groups is.
	Chosen bool
}

// RunnerAt is a runner as GitHub sees it now.
type RunnerAt struct {
	ID   int // the one that RemoveRunner takes
	Name string
	// Online says that it is connected, and Busy that it has a job.
	Online, Busy bool
}

// Address reads the number of the address, which every credential that reaches the address may.
func (c *Client) Address(ctx context.Context) (Address, error) {
	if c.at.Scope == address.Enterprise {
		return Address{}, nil
	}
	return ask(ctx, "read the number of the address", repeating, func(ctx context.Context) (Address, error) {
		var said struct {
			ID      int64 `json:"id"`
			Private *bool `json:"private"` // an organization has none
		}
		if err := c.get(ctx, c.path(), &said); err != nil {
			return Address{}, err
		}
		repository := c.at.Scope == address.Repository
		if said.ID == 0 || repository && said.Private == nil {
			return Address{}, lacking("id, or does not say whether it is private")
		}
		return Address{Number: said.ID, Public: repository && !*said.Private}, nil
	})
}

// Groups gives every runner group of the address. A repository has one, which is open to that
// repository alone.
//
// Like Admitted and RunnersOf, it is for a token or an App with the permission that registers
// runners at the address: for an organization, the scope admin:org of a token, or the
// permission of its self-hosted runners for an App.
func (c *Client) Groups(ctx context.Context) ([]Group, error) {
	if c.at.Scope == address.Repository {
		at, err := c.Address(ctx)
		if err != nil {
			return nil, err
		}
		only, err := c.defaultGroup(ctx)
		if err != nil {
			return nil, err
		}
		return []Group{{ID: only.ID, Name: only.Name, Default: true, Public: at.Public, Chosen: true}}, nil
	}
	said, err := list(ctx, c, "list the runner groups", "/actions/runner-groups", func(p page) []groupSaid { return p.Groups })
	if err != nil {
		return nil, err
	}
	all := make([]Group, len(said))
	for i, one := range said {
		all[i] = Group{ID: one.ID, Name: one.Name, Default: *one.Default, Public: *one.Public,
			Chosen: one.Visibility == "selected" && c.at.Scope == address.Organization}
	}
	return all, nil
}

// defaultGroup is the runner group that every address has, as the Actions service has it.
func (c *Client) defaultGroup(ctx context.Context) (*scaleset.RunnerGroup, error) {
	return ask(ctx, fmt.Sprintf("find runner group %q", scaleset.DefaultRunnerGroup), repeating, func(ctx context.Context) (*scaleset.RunnerGroup, error) {
		group, err := c.c.GetRunnerGroupByName(ctx, scaleset.DefaultRunnerGroup)
		if err == nil && group.ID == 0 {
			return nil, lacking("id")
		}
		return group, err
	})
}

// Admitted gives the number of every repository that a Chosen group is open to. Of another
// group it says nothing, and its answer may be an empty list.
func (c *Client) Admitted(ctx context.Context, group int) ([]int64, error) {
	op := fmt.Sprintf("list the repositories of runner group %d", group)
	switch c.at.Scope {
	case address.Enterprise:
		return nil, &Error{Op: op, Words: "a group of an enterprise is open to organizations", kind: ErrFailed}
	case address.Repository:
		at, err := c.Address(ctx)
		if err != nil {
			return nil, err
		}
		return []int64{at.Number}, nil
	case address.Organization:
	}
	said, err := list(ctx, c, op, fmt.Sprintf("/actions/runner-groups/%d/repositories", group), func(p page) []repositorySaid { return p.Repositories })
	if err != nil {
		return nil, err
	}
	all := make([]int64, len(said))
	for i, one := range said {
		all[i] = one.ID
	}
	return all, nil
}

// RunnersOf gives every runner of a scale set. The list of GitHub has those of the whole address
// and does not say whose they are, so the Actions service is asked for each one, by its name:
// nothing says that both give it one number. A runner that left meanwhile is not told.
func (c *Client) RunnersOf(ctx context.Context, set int) ([]RunnerAt, error) {
	said, err := list(ctx, c, "list the runners", "/actions/runners", func(p page) []runnerSaid { return p.Runners })
	if err != nil {
		return nil, err
	}
	var all []RunnerAt
	for _, one := range said {
		runner, err := c.registered(ctx, one.Name)
		if err != nil {
			return nil, err
		}
		if runner != nil && runner.RunnerScaleSetID == set {
			// A status that is new counts as online, since what is offline may be deleted.
			all = append(all, RunnerAt{ID: runner.ID, Name: one.Name, Online: one.Status != "offline", Busy: *one.Busy})
		}
	}
	return all, nil
}
