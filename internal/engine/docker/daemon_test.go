// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// TestADockerThatIsOfNoUseIsToldFromOneThatIsNotThere, since one is started and
// the other is updated.
func TestADockerThatIsOfNoUseIsToldFromOneThatIsNotThere(t *testing.T) {
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Api-Version", "1.12") }))
	defer old.Close()
	for _, c := range []struct {
		host, says string
		away       bool
	}{
		{"unix:///nowhere/docker.sock", "daemon unreachable", true}, {strings.Replace(old.URL, "http", "tcp", 1), "API version is unusable", false},
	} {
		t.Setenv(client.EnvOverrideHost, c.host)
		t.Setenv(client.EnvOverrideAPIVersion, "") // one that is set is taken with no question
		t.Setenv(client.EnvOverrideCertPath, "")
		if _, err := NewEngine(t.Context()); err == nil || !strings.Contains(err.Error(), c.says) || errors.Is(err, engine.ErrUnavailable) != c.away {
			t.Errorf("got %v; want an error that says %q", err, c.says)
		}
	}
}

// TestAnOlderDockerInThePlaceOfAnotherSaysWhatItIs, though it refuses the API of the one before: taken
// for one that is away, nobody would begin again with it.
func TestAnOlderDockerInThePlaceOfAnotherSaysWhatItIs(t *testing.T) {
	version, speaks := "29.11.0", "1.57"
	of := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", speaks)
		w.Header().Set("Content-Type", "application/json")
		if asked, _, is := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v"), "/"); is && asked > speaks {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, `{"message":"client version %s is too new. Maximum supported API version is %s"}`, asked, speaks)
			return
		}
		fmt.Fprintf(w, `{"Version":%q,"Arch":"arm64","CgroupVersion":"2"}`, version)
	}))
	t.Cleanup(of.Close)
	t.Setenv(client.EnvOverrideHost, strings.Replace(of.URL, "http", "tcp", 1))
	t.Setenv(client.EnvOverrideAPIVersion, "")
	t.Setenv(client.EnvOverrideCertPath, "")
	e, err := NewEngine(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	for range 2 {
		if facts, err := e.Facts(t.Context()); err != nil || facts.Version != version {
			t.Errorf("got %+v, %v; want the version %s", facts, err, version)
		}
		version, speaks = "29.10.1", "1.55"
	}
}

// machineOf is a Docker that says these things of itself.
func machineOf(t *testing.T, version string, info map[string]any) *Engine {
	return engineOf(t, func(r *http.Request) (int, any, error) {
		if strings.HasSuffix(r.URL.Path, "/version") {
			return http.StatusOK, map[string]any{"Version": version, "Arch": "arm64"}, nil
		}
		return http.StatusOK, info, nil
	})
}

// TestTheFactsAreThoseOfTheMachine. A job with no wall has every right, and Docker gives
// them to no container whose users it remaps.
func TestTheFactsAreThoseOfTheMachine(t *testing.T) {
	plain := engine.Facts{
		Name: "docker", Version: Floor, ID: "an-id", Kernel: "6.12.0", Architecture: "arm64", Folder: "/data/docker", Cgroups: 2,
		Processors: 6 * engine.Processor, Memory: 8 << 30, Walls: []engine.Wall{engine.WallNone}, Supported: true, Floor: Floor,
	}
	other := plain
	other.Cgroups, other.Firewall, other.Outlives, other.Rootless, other.Remapped, other.Walls = 1, "nftables", true, true, true, nil
	for name, c := range map[string]struct {
		info map[string]any
		want engine.Facts
	}{
		"a plain one": {map[string]any{
			"ID": "an-id", "KernelVersion": "6.12.0", "Architecture": "aarch64", "CgroupVersion": "2", "NCPU": 6, "MemTotal": 8 << 30, "DockerRootDir": "/data/docker",
			"SecurityOptions": []string{"name=seccomp,profile=/userns.json"}, // the path of a profile is no option
		}, plain},
		"another": {map[string]any{
			"ID": "an-id", "KernelVersion": "6.12.0", "Architecture": "aarch64", "CgroupVersion": "1", "NCPU": 6, "MemTotal": 8 << 30, "DockerRootDir": "/data/docker",
			"SecurityOptions": []string{"name=rootless", "name=userns"}, "LiveRestoreEnabled": true, "FirewallBackend": map[string]any{"Driver": "nftables"},
		}, other},
	} {
		if got, err := machineOf(t, Floor, c.info).Facts(t.Context()); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got  %+v, %v\nwant %+v", name, got, err, c.want)
		}
	}
	if got, err := machineOf(t, Floor, map[string]any{"CgroupVersion": ""}).Facts(t.Context()); err == nil {
		t.Errorf("a machine with no cgroups gave %+v", got)
	}
}

// TestTheFloorIsToldAndNotImposed: an older engine gives its facts like any other,
// and they say that it is not supported and from which version on one is.
func TestTheFloorIsToldAndNotImposed(t *testing.T) {
	for version, want := range map[string]bool{
		"29.9.9": false, Floor + "-rc.1": false, Floor: true, Floor + "+dfsg1": true, Floor + "-0ubuntu1": true, "30.0.0": true, "dev": false,
	} {
		if facts, err := machineOf(t, version, map[string]any{"CgroupVersion": "2"}).Facts(t.Context()); err != nil || facts.Supported != want || facts.Floor != Floor {
			t.Errorf("the version %q is told as %+v, %v; want it supported: %v", version, facts, err, want)
		}
	}
}
