// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"

	"github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
)

// What the commands reach outside of this program. A test puts here a daemon
// that never answers, or a GitHub that refuses, since no real one does on order.
var (
	openEngine = docker.New
	openGitHub = func(cfg githubactions.ClientConfig) (scaleSets, error) { return githubactions.NewClient(cfg) }
)

// scaleSets is what uninstall asks of GitHub.
type scaleSets interface {
	ScaleSetByName(ctx context.Context, group, name string) (githubactions.ScaleSet, bool, error)
	DeleteScaleSet(ctx context.Context, id int) error
}
