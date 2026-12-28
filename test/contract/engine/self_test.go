// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine_test

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
)

// findsItself starts a controller in the ways that an operator may, by the docker
// command, and compares what it learns of its container with what the command says.
func findsItself(t *testing.T, h enginetest.Host) {
	_, digest, _ := strings.Cut(h.Image, "@")
	data, hosts := h.Instance+"-data", filepath.Join(t.TempDir(), "hosts")
	h.Place(engine.KindVolume, data, nil)
	if err := os.WriteFile(hosts, []byte("127.0.0.1 localhost\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Pulled by its tag too, so that it has both names.
	command(t, nil, "pull", "--quiet", leavesNo(t, h.Engine, h.Tag))
	other := created(t, h.Image, []string{"--network=none"}, "waits")
	command(t, nil, "start", other)

	const label = "--label=io.runpool.controller=true"
	for name, test := range map[string]struct {
		image   string // empty for the one with a digest
		options []string
		before  func(t *testing.T) // between its creation and its start
		digest  string
		returns bool
		machine bool   // it is on the network of the machine
		says    string // empty when it is found
	}{
		"by the digest of its image":       {options: []string{label}, digest: digest},
		"by a tag":                         {image: h.Tag, options: []string{label}, digest: digest},
		"of an image that no registry has": {image: h.Untagged, options: []string{label}},
		"by a tag that a later image took": {
			image: h.Tag, options: []string{label}, digest: digest,
			before: func(t *testing.T) {
				t.Cleanup(func() { command(t, nil, "tag", h.Image, h.Tag) })
				command(t, nil, "tag", h.Untagged, h.Tag)
			},
		},
		"on the network of the machine":            {options: []string{label, "--network=host"}, digest: digest, machine: true},
		"with no network":                          {options: []string{label, "--network=none"}, digest: digest},
		"with a file of the operator":              {options: []string{label, "--volume=" + hosts + ":/etc/hosts:ro"}, digest: digest},
		"with a host name of an operator":          {options: []string{label, "--hostname=" + other[:12]}, digest: digest},
		"that Docker always starts again":          {options: []string{label, "--restart=always"}, digest: digest, returns: true},
		"that Docker starts unless it was stopped": {options: []string{label, "--restart=unless-stopped"}, digest: digest},
		"with no label":                            {says: "has no label io.runpool.controller=true"},
		"on the network of another container":      {options: []string{label, "--network=container:" + other}, says: "the container " + other + " has no label"},
	} {
		t.Run(name, func(t *testing.T) {
			image := cmp.Or(test.image, h.Image)
			options := append([]string{"--volume=" + data + ":/data", "--volume=" + socket() + ":/var/run/docker.sock"}, test.options...)
			want := engine.Self{Container: created(t, image, options, "finds itself"), Returns: test.returns, OnMachine: test.machine}
			want.Image.ID = command(t, nil, "image", "inspect", "--format={{.Id}}", image)
			if test.before != nil {
				test.before(t)
			}
			said, err := ask(nil, "start", "--attach", want.Container)
			if test.says != "" {
				if err == nil || !strings.Contains(err.Error(), test.says) {
					t.Errorf("it said %q, %v; want %q", said, err, test.says)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got engine.Self
			// One that starts again may have said it twice.
			if err := json.NewDecoder(strings.NewReader(said)).Decode(&got); err != nil {
				t.Fatalf("%v: %s", err, said)
			}
			if got.Container != want.Container || got.Image.ID != want.Image.ID || got.Image.Digest != test.digest ||
				got.Returns != want.Returns || got.OnMachine != want.OnMachine {
				t.Errorf("it is %+v; want %+v, with the digest %q", got, want, test.digest)
			}
			if at := command(t, nil, "volume", "inspect", "--format={{.Mountpoint}}", data); got.Folders["/data"] != at {
				t.Errorf("its folder /data is %q on the machine; want %q", got.Folders["/data"], at)
			}
		})
	}
}

// created makes a container of the guest, and takes it away at the end.
func created(t *testing.T, image string, options []string, does ...string) (id string) {
	t.Helper()
	args := append([]string{"create", "--entrypoint=" + enginetest.GuestPath}, options...)
	id = command(t, nil, append(append(args, image), does...)...)
	t.Cleanup(func() { command(t, nil, "rm", "--force", id) })
	return id
}

// socket is that of the Docker of the machine, on that machine.
func socket() string {
	if path, ok := strings.CutPrefix(os.Getenv("DOCKER_HOST"), "unix://"); ok {
		return path
	}
	return "/var/run/docker.sock"
}
