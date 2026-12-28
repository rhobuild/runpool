// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// Scope is where a runner is registered: an organization, or one repository.
type Scope struct{ route, name string }

// OfOrganization is the scope of the runners of a whole organization.
func OfOrganization(name string) Scope { return Scope{"/orgs/{organization}", name} }

// OfRepository is the scope of the runners of one repository.
func OfRepository(repo Repository) Scope { return Scope{"/repos/{repository}", string(repo)} }

// Runner is how GitHub says that a runner stands.
type Runner struct {
	Status string `json:"status"` // online or offline
	Busy   bool   `json:"busy"`
}

// Runner reads one runner by its number.
func (c *Client) Runner(ctx context.Context, at Scope, runner int64) (Runner, error) {
	var now Runner
	err := c.call(ctx, http.MethodGet, at.route+"/actions/runners/{runner}", strings.NewReplacer(
		"{organization}", at.name, "{repository}", at.name, "{runner}", strconv.FormatInt(runner, 10)), nil, &now)
	return now, err
}

const (
	groups   = "/orgs/{organization}/actions/runner-groups"
	oneGroup = groups + "/{group}"
)

// NewGroup makes a group of runners that serves these repositories alone, and
// gives its number.
func (c *Client) NewGroup(ctx context.Context, organization, name string, repositories []int64) (int64, error) {
	var made struct {
		ID int64 `json:"id"`
	}
	err := c.call(ctx, http.MethodPost, groups, strings.NewReplacer("{organization}", organization), map[string]any{
		"name": name, "visibility": "selected", "selected_repository_ids": repositories,
	}, &made)
	if err == nil && made.ID == 0 {
		err = fmt.Errorf("%s %s: GitHub made a group of runners and did not say which", http.MethodPost, groups)
	}
	return made.ID, err
}

// Groups reads the numbers of the groups of runners of an organization.
func (c *Client) Groups(ctx context.Context, organization string) ([]int64, error) {
	there, err := c.list(ctx, groups+"?", strings.NewReplacer("{organization}", organization))
	var numbers []int64
	for _, one := range there.Groups {
		numbers = append(numbers, one.ID)
	}
	return numbers, err
}

// GroupRepositories reads the numbers of the repositories that a group serves.
func (c *Client) GroupRepositories(ctx context.Context, organization string, group int64) ([]int64, error) {
	served, err := c.list(ctx, oneGroup+"/repositories?", groupOf(organization, group))
	var numbers []int64
	for _, one := range served.Repositories {
		numbers = append(numbers, one.ID)
	}
	return numbers, err
}

// DeleteGroup removes one group of runners.
func (c *Client) DeleteGroup(ctx context.Context, organization string, group int64) error {
	return c.call(ctx, http.MethodDelete, oneGroup, groupOf(organization, group), nil, nil)
}

func groupOf(organization string, group int64) *strings.Replacer {
	return strings.NewReplacer("{organization}", organization, "{group}", strconv.FormatInt(group, 10))
}
