// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"maps"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// machineOf is a Docker that says these things of itself, beside what each one
// says.
func machineOf(t *testing.T, more map[string]any) *Engine {
	t.Helper()
	info := map[string]any{"ID": "an-id", "KernelVersion": "6.12.0", "Architecture": "aarch64", "CgroupVersion": "2", "NCPU": 6, "MemTotal": 8 << 30}
	maps.Copy(info, more)
	return engineOf(t, func(r *http.Request) (int, any, error) {
		if strings.HasSuffix(r.URL.Path, "/version") {
			return http.StatusOK, map[string]any{"Version": Floor, "Arch": "arm64"}, nil
		}
		return http.StatusOK, info, nil
	})
}

func TestTheFactsAreThoseOfTheMachine(t *testing.T) {
	plain := engine.Facts{
		Name: "docker", Version: Floor, ID: "an-id", Kernel: "6.12.0", Architecture: "arm64", Cgroups: 2,
		Processors: 6 * engine.Processor, Memory: 8 << 30, Walls: []engine.Wall{engine.WallNone}, Supported: true, Floor: Floor,
	}
	for name, c := range map[string]struct {
		more map[string]any
		want func(*engine.Facts)
	}{
		"a plain one":              {nil, func(*engine.Facts) {}},
		"the older cgroups":        {map[string]any{"CgroupVersion": "1"}, func(f *engine.Facts) { f.Cgroups = 1 }},
		"its firewall":             {map[string]any{"FirewallBackend": map[string]any{"Driver": "nftables"}}, func(f *engine.Facts) { f.Firewall = "nftables" }},
		"its containers live on":   {map[string]any{"LiveRestoreEnabled": true}, func(f *engine.Facts) { f.Outlives = true }},
		"it does not run as root":  {map[string]any{"SecurityOptions": []string{"name=rootless"}}, func(f *engine.Facts) { f.Rootless = true }},
		"it has an option of path": {map[string]any{"SecurityOptions": []string{"name=seccomp,profile=/userns.json"}}, func(*engine.Facts) {}},
	} {
		t.Run(name, func(t *testing.T) {
			want := plain
			c.want(&want)
			if got, err := machineOf(t, c.more).Facts(t.Context()); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("got  %+v, %v\nwant %+v", got, err, want)
			}
		})
	}
	if got, err := machineOf(t, map[string]any{"CgroupVersion": ""}).Facts(t.Context()); err == nil {
		t.Errorf("a machine with no cgroups gave %+v", got)
	}
	silent := engineOf(t, func(r *http.Request) (int, any, error) {
		if strings.HasSuffix(r.URL.Path, "/version") {
			return said(http.StatusInternalServerError, "it cannot be read")
		}
		return http.StatusOK, map[string]any{"CgroupVersion": "2"}, nil
	})
	if got, err := silent.Facts(t.Context()); err == nil {
		t.Errorf("a Docker that does not say its version gave %+v", got)
	}
}

// TestARemappedEngineHasNoWallYet: Docker refuses there the container that a job
// with no wall is.
func TestARemappedEngineHasNoWallYet(t *testing.T) {
	facts, err := machineOf(t, map[string]any{"SecurityOptions": []string{"name=seccomp,profile=builtin", "name=userns"}}).Facts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !facts.Remapped || len(facts.Walls) != 0 {
		t.Errorf("remapped: %v, with the walls %v; want it remapped, with none", facts.Remapped, facts.Walls)
	}
}
