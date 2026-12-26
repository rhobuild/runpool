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
		switch strings.Join(args, " ") {
		case "version --format {{json .}}":
			return []byte(version), nil
		case "info --format {{json .}}":
			return []byte(info), nil
		}
		return nil, errors.New("another question")
	}
}

func TestTheFactsAreThoseOfTheEngine(t *testing.T) {
	want := Facts{Cell: Cell{"29.10.2", "overlay2", "none", "24.04", "arm64"},
		Kernel: "6.17.0", Containerd: "v2.4.3", Runc: "1.5.3", Cgroups: "2 by systemd"}
	if got, err := Read(t.Context(), answers(version, overlay)); err != nil || got != want {
		t.Errorf("it read %+v, %v; want %+v", got, err, want)
	}
	for name, one := range map[string]struct{ version, info, says string }{
		"no engine answers":        {version: "", info: overlay, says: "docker version"},
		"it answers with an error": {version, `{"ServerErrors":["the disk is full"]}`, "the disk is full"},
		"it answers with no JSON":  {version, "29.10.2", "docker info"},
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

func TestTheStoreIsWhatTheEngineSays(t *testing.T) {
	for _, test := range []struct{ name, driver, want, refused string }{
		{"the store of containerd", ofContainerd, "containerd", ""},
		{"the older one", `"Driver":"overlay2","DriverStatus":[["Backing Filesystem","extfs"]]`, "overlay2", ""},
		{"another snapshotter", `"Driver":"native","DriverStatus":[["driver-type","io.containerd.snapshotter.v1"]]`, "", `"native"`},
		{"another driver", `"Driver":"vfs"`, "", `"vfs"`},
		{"a driver with the name of a snapshotter", `"Driver":"overlayfs"`, "", `"overlayfs"`},
		{"none", `"Driver":""`, "", `""`},
	} {
		got, err := Read(t.Context(), answers(version, "{"+test.driver+"}"))
		if got.Cell.Store != test.want || (err == nil) != (test.refused == "") || err != nil && !strings.Contains(err.Error(), test.refused) {
			t.Errorf("%s: it read %q, %v", test.name, got.Cell.Store, err)
		}
	}
}

func TestTheIsolationIsWhatTheEngineSays(t *testing.T) {
	for _, test := range []struct{ name, options, want, refused string }{
		{"none", `"name=apparmor","name=cgroupns"`, "none", ""},
		{"users that are others outside", `"name=apparmor","name=userns"`, "userns", ""},
		{"a profile whose path has the words", `"name=seccomp,profile=/etc/name=userns/name=rootless"`, "none", ""},
		{"an engine that is not root", `"name=userns","name=rootless"`, "", "does not run as root"},
	} {
		got, err := Read(t.Context(), answers(version, `{`+ofContainerd+`,"SecurityOptions":[`+test.options+`]}`))
		if got.Cell.Isolation != test.want || (err == nil) != (test.refused == "") || err != nil && !strings.Contains(err.Error(), test.refused) {
			t.Errorf("%s: it read %q, %v", test.name, got.Cell.Isolation, err)
		}
	}
}
