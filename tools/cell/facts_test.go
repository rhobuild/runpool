// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package cell

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// What the docker command writes, with the fields that are read.
const (
	version = `{"Client":{"Version":"29.10.1","Arch":"amd64"},"Server":{"Version":"29.10.2","Arch":"arm64","Os":"linux","Components":[` +
		`{"Name":"Engine","Version":"29.10.2"},{"Name":"containerd","Version":"v2.4.3"},{"Name":"runc","Version":"1.5.3"}]}}`
	overlay = `{"Driver":"overlay2","DriverStatus":[["Backing Filesystem","extfs"],["Supports d_type","true"]],"OSVersion":"24.04",` +
		`"KernelVersion":"6.17.0","CgroupDriver":"systemd","CgroupVersion":"2",` +
		`"SecurityOptions":["name=apparmor","name=seccomp,profile=builtin","name=cgroupns"]}`
	ofContainerd = `"Driver":"overlayfs","DriverStatus":[["driver-type","io.containerd.snapshotter.v1"]]`
)

// answers gives a docker command that writes these texts.
func answers(version, info string) func(context.Context, ...string) ([]byte, error) {
	return func(_ context.Context, args ...string) ([]byte, error) {
		return []byte(map[string]string{"version": version, "info": info}[args[0]]), nil
	}
}

func TestTheFactsAreThoseOfTheEngine(t *testing.T) {
	want := Facts{Cell: Cell{"29.10.2", "overlay2", "none", "24.04", "arm64"},
		Kernel: "6.17.0", Containerd: "v2.4.3", Runc: "1.5.3", Cgroups: "2 by systemd"}
	if got, err := Read(t.Context(), answers(version, overlay)); err != nil || got != want {
		t.Errorf("it read %+v, %v; want %+v", got, err, want)
	}
	info := `{` + ofContainerd + `,"SecurityOptions":["name=userns","name=seccomp,profile=/etc/name=rootless"]}`
	if got, err := Read(t.Context(), answers(version, info)); err != nil || got.Cell.Store != "containerd" || got.Cell.Isolation != "userns" {
		t.Errorf("of %s it read %+v, %v", info, got, err)
	}
}

// TestAnEngineThatIsNotKnownIsNoFact: a check would pass by the name of another machine.
func TestAnEngineThatIsNotKnownIsNoFact(t *testing.T) {
	for name, one := range map[string]struct{ version, info, says string }{
		"no engine answers":        {"", overlay, "docker version"},
		"it answers with an error": {version, `{"ServerErrors":["the disk is full"]}`, "the disk is full"},
		"another snapshotter":      {version, `{"Driver":"native","DriverStatus":[["driver-type","io.containerd.snapshotter.v1"]]}`, `"native"`},
		"an older overlayfs":       {version, `{"Driver":"overlayfs"}`, `"overlayfs"`},
		"it is not root":           {version, `{` + ofContainerd + `,"SecurityOptions":["name=userns","name=rootless"]}`, "does not run as root"},
	} {
		if got, err := Read(t.Context(), answers(one.version, one.info)); err == nil || !strings.Contains(err.Error(), one.says) {
			t.Errorf("%s: it read %+v, %v", name, got, err)
		}
	}
	// With no engine the command fails, and writes what it knows of itself.
	away := errors.New("no engine")
	if got, err := Read(t.Context(), func(context.Context, ...string) ([]byte, error) {
		return []byte(`{"Client":{"Version":"29.10.2"},"Server":null}`), away
	}); !errors.Is(err, away) {
		t.Errorf("a command that fails gives %+v, %v", got, err)
	}
}
