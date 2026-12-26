// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const ofDocker = "test/contract/docker"

func init() { Engine = append(Engine, live...) }

// live is what the adapter would ask of Docker and get wrong. A stand-in answers what
// its test wrote, so only an engine shows what comes of it.
var live = []Fault{
	{
		Name: "an image that the machine does not have is never pulled",
		File: docker,
		Old:  "if err != nil && cerrdefs.IsNotFound(err) {",
		New:  "if false {",
		Test: "TestPullOnMissingImage",
		In:   ofDocker,
	},
	{
		Name: "a job takes every processor of the machine",
		File: docker,
		Old:  "			NanoCPUs:     spec.NanoCPUs,\n",
		Test: "TestResourceLimits",
		In:   ofDocker,
	},
	{
		Name: "a folder in memory has no size",
		File: docker,
		Old:  "spec.Tmpfs,",
		New: `func() map[string]string {
			all := map[string]string{}
			for folder := range spec.Tmpfs {
				all[folder] = "rw"
			}
			return all
		}(),`,
		Test: "TestContainerDiskFull",
		In:   ofDocker,
	},
	{
		Name: "a job that is cancelled leaves its helper on the machine",
		File: docker,
		Old:  "context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)",
		New:  "context.WithTimeout(ctx, 30*time.Second)",
		Test: "TestCleanupSurvivesCancellation",
		In:   ofDocker,
	},
	{
		Name: "a command in a container goes on after whoever asked for it",
		File: "internal/engine/docker/exec.go",
		Old:  "	defer closeOnDone(ctx, attach)()\n",
		Test: "TestExecHonoursItsContext",
		In:   ofDocker,
	},
	{
		Name: "an isolated network has a gateway",
		File: "internal/engine/docker/network.go",
		Old:  "		opts.Options = isolatedGatewayOptions()\n",
		Test: "TestAnIsolatedNetworkHasNoGateway",
		In:   ofDocker,
	},
}
