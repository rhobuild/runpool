// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"fmt"
	"slices"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/security"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// Facts asks a Docker that refuses the question by a connection of its own. Nothing
// but the version of the API can be wrong in it, so an older Docker has taken the
// place of the one that this program knew, and is to be told from one that is away.
func (e *Engine) Facts(ctx context.Context) (engine.Facts, error) {
	facts, err := e.facts(ctx)
	if !cerrdefs.IsInvalidArgument(err) {
		return facts, err
	}
	cli, err := connect(ctx)
	if err != nil {
		return engine.Facts{}, ofDocker(ctx, err)
	}
	defer cli.Close()
	return (&Engine{cli: cli}).facts(ctx)
}

// facts asks two questions, since only the answer about the version has the
// architecture in the words of Go.
func (e *Engine) facts(ctx context.Context) (engine.Facts, error) {
	info, err := e.info(ctx)
	if err != nil {
		return engine.Facts{}, err
	}
	version, err := e.cli.ServerVersion(ctx, client.ServerVersionOptions{})
	if err != nil {
		return engine.Facts{}, fmt.Errorf("ask Docker for its version: %w", ofDocker(ctx, err))
	}
	facts := engine.Facts{
		Name: "docker", Version: version.Version, ID: info.ID, Kernel: info.KernelVersion, Architecture: version.Arch, Folder: info.DockerRootDir,
		Processors: int64(info.NCPU) * engine.Processor, Memory: info.MemTotal,
		Rootless: hasOption(info.SecurityOptions, "rootless"), Remapped: hasOption(info.SecurityOptions, "userns"),
		Outlives: info.LiveRestoreEnabled, Supported: Supports(version.Version), Floor: Floor,
	}
	switch info.CgroupVersion {
	case "1":
		facts.Cgroups = 1
	case "2":
		facts.Cgroups = 2
	default:
		return engine.Facts{}, fmt.Errorf("this machine has the cgroups %q by what Docker says, and they are 1 or 2", info.CgroupVersion)
	}
	if info.FirewallBackend != nil {
		facts.Firewall = info.FirewallBackend.Driver
	}
	// Docker gives every right to no container whose users it remaps, and a job with
	// no wall has them all.
	if !facts.Remapped {
		facts.Walls = []engine.Wall{engine.WallNone}
	}
	return facts, nil
}

// info asks Docker about this machine. Of an answer that ends in the middle the
// library keeps the text alone, so a Docker that goes away there is not told as
// one that does not answer.
func (e *Engine) info(ctx context.Context) (system.Info, error) {
	asked, err := e.cli.Info(ctx, client.InfoOptions{})
	if err != nil {
		return system.Info{}, fmt.Errorf("ask Docker about this machine: %w", ofDocker(ctx, err))
	}
	return asked.Info, nil
}

// hasOption says whether a daemon runs with one of its options of security. Each
// is a name with values beside it, and one of those may be a path.
func hasOption(options []string, name string) bool {
	return slices.ContainsFunc(security.DecodeOptions(options), func(one security.Option) bool { return one.Name == name })
}
