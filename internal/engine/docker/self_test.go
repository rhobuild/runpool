// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

const (
	sixtyFour = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	ours      = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	another   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// ownMount is the line of the kernel for one of the files that Docker mounts.
func ownMount(container, file string) string {
	return mountOf("/var/lib/docker/containers/"+container+"/"+filepath.Base(file), file)
}

func mountOf(from, to string) string {
	return "873 850 259:1 " + from + " " + to + " rw,relatime - ext4 /dev/root rw,discard\n"
}

// mounted writes the file that the kernel would give.
func mounted(t *testing.T, lines ...string) (file string) {
	t.Helper()
	file = filepath.Join(t.TempDir(), "mountinfo")
	root := "850 790 0:52 / / rw,relatime - overlay overlay rw\n"
	if err := os.WriteFile(file, []byte(root+strings.Join(lines, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// TestOurOwnContainerIsFoundOrSaidWhy: each reason has a text of its own, since
// what to do about it is another thing.
func TestOurOwnContainerIsFoundOrSaidWhy(t *testing.T) {
	all := []string{ownMount(ours, "/etc/hostname"), ownMount(ours, "/etc/hosts"), ownMount(ours, "/etc/resolv.conf")}
	labelled := map[string]string{labelController: "true"}
	theirs := mountOf("/srv/hosts", "/etc/hosts")
	for name, c := range map[string]struct {
		mounts []string
		labels map[string]string
		policy string
		on     string // its network
		absent bool
		says   string // empty when it is found
	}{
		"with the three files of Docker":     {mounts: all, labels: labelled, policy: "always"},
		"with a file of the operator":        {mounts: []string{all[0], theirs, all[2]}, labels: labelled, policy: "unless-stopped"},
		"on the network of the machine":      {mounts: all, labels: labelled, policy: "always", on: "host"},
		"on a network that is named so":      {mounts: all, labels: labelled, policy: "always", on: "hosts"},
		"with one file of Docker left":       {mounts: []string{all[2]}, labels: labelled, policy: "no"},
		"with its files on a disk":           {mounts: []string{mountOf("/"+ours+"/hosts", "/etc/hosts")}, labels: labelled, policy: "no"},
		"with its files behind a link":       {mounts: []string{mountOf("/srv/docker-containers/"+ours+"/hosts", "/etc/hosts")}, labels: labelled, policy: "no"},
		"of a Docker in a container":         {mounts: []string{mountOf("/"+another+"/_data/containers/"+ours+"/hosts", "/etc/hosts")}, labels: labelled, policy: "no"},
		"outside of a container":             {says: "is in no container"},
		"in a container of another engine":   {mounts: []string{mountOf("/var/lib/containerd/sandboxes/"+ours+"/hostname", "/etc/hostname")}, says: "is in no container"},
		"with every file of the operator":    {mounts: []string{theirs}, says: "is in no container"},
		"beside the folder of a container":   {mounts: []string{mountOf("/var/lib/docker/containers/"+ours+"/hosts", "/srv/hosts")}, says: "is in no container"},
		"with the files of two containers":   {mounts: []string{all[0], ownMount(another, "/etc/hosts")}, says: "name two containers"},
		"in one that this Docker has not":    {mounts: all, absent: true, says: "ask Docker for the container " + ours},
		"in one with no label":               {mounts: all, says: "has no label"},
		"in one that says it is none of his": {mounts: all, labels: map[string]string{labelController: "false"}, says: "has no label"},
	} {
		t.Run(name, func(t *testing.T) {
			e := engineOf(t, func(r *http.Request) (int, any, error) {
				switch asked := strings.TrimPrefix(r.URL.Path, "/v1.57"); {
				case asked == "/containers/"+ours+"/json" && !c.absent:
					return http.StatusOK, map[string]any{
						"Id": ours, "Image": "sha256:" + sixtyFour, "Config": map[string]any{"Labels": c.labels, "Image": "registry.example/runpool:2"},
						"HostConfig": map[string]any{"RestartPolicy": map[string]any{"Name": c.policy}, "NetworkMode": c.on},
						"Mounts": []map[string]any{
							{"Type": "bind", "Source": "/etc/runpool", "Destination": "/config"},
							{"Type": "volume", "Name": "state", "Source": "/var/lib/docker/volumes/state/_data", "Destination": "/state"},
							{"Type": "tmpfs", "Destination": "/tmp"},
						},
					}, nil
				case asked == "/images/sha256:"+sixtyFour+"/json":
					return http.StatusOK, map[string]any{"Id": "sha256:" + sixtyFour, "RepoDigests": []string{
						"localhost:5000/copy@sha256:" + another, "registry.example/runpool@sha256:" + ours}}, nil
				}
				return said(http.StatusNotFound, "no such thing: "+r.URL.Path)
			})
			e.mounts = mounted(t, c.mounts...)
			self, err := e.Self(t.Context())
			if c.says != "" {
				if err == nil || !strings.Contains(err.Error(), c.says) || errors.Is(err, engine.ErrNotFound) != c.absent {
					t.Errorf("got %+v, %v; want an error that says %q", self, err, c.says)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if self.Container != ours || self.Returns != (c.policy == "always") || self.OnMachine != (c.on == "host") {
				t.Errorf("got %+v", self)
			}
			if self.Image.ID != "sha256:"+sixtyFour || self.Image.Digest != "sha256:"+ours {
				t.Errorf("its image is %+v; want it by its ID, with the digest of the name that it was started by", self.Image)
			}
			if want := map[string]string{"/config": "/etc/runpool", "/state": "/var/lib/docker/volumes/state/_data"}; !maps.Equal(self.Folders, want) {
				t.Errorf("its folders are %v; want %v", self.Folders, want)
			}
		})
	}
}

func TestAMachineWithNoListOfMountsIsSaid(t *testing.T) {
	e := engineOf(t, nil)
	e.mounts = filepath.Join(t.TempDir(), "none")
	if self, err := e.Self(t.Context()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("got %+v, %v", self, err)
	}
}
