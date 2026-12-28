// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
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
	theirs := mountOf("/srv/hosts", "/etc/hosts")
	for name, c := range map[string]struct {
		mounts []string
		label  string
		policy string
		on     string // its network
		says   string // empty when it is found
	}{
		"with the three files of Docker":   {mounts: all, label: "true", policy: "always"},
		"with a file of the operator":      {mounts: []string{all[0], theirs, all[2]}, label: "true", policy: "unless-stopped"},
		"on the network of the machine":    {mounts: all, label: "true", policy: "always", on: "host"},
		"with its files on a disk":         {mounts: []string{mountOf("/"+ours+"/hosts", "/etc/hosts")}, label: "true"},
		"of a Docker in a container":       {mounts: []string{mountOf("/"+another+"/_data/containers/"+ours+"/hosts", "/etc/hosts")}, label: "true"},
		"in a container of another engine": {mounts: []string{mountOf("/var/lib/containerd/sandboxes/"+ours+"/hostname", "/etc/hostname")}, says: "is in no container"},
		"beside the folder of a container": {mounts: []string{mountOf("/var/lib/docker/containers/"+ours+"/hosts", "/srv/hosts")}, says: "is in no container"},
		"with the files of two containers": {mounts: []string{all[0], ownMount(another, "/etc/hosts")}, says: "name two containers"},
		"in one that this Docker has not":  {mounts: []string{ownMount(another, "/etc/hosts")}, says: "ask Docker for the container " + another},
		"in one that is no controller":     {mounts: all, label: "false", says: "has no label"},
	} {
		e := engineOf(t, func(r *http.Request) (int, any, error) {
			switch strings.TrimPrefix(r.URL.Path, "/v1.57") {
			case "/containers/" + ours + "/json":
				return http.StatusOK, map[string]any{
					"Id": ours, "Image": imageID, "Config": map[string]any{"Labels": map[string]string{labelController: c.label}, "Image": "registry.example/runpool:2"},
					"HostConfig": map[string]any{"RestartPolicy": map[string]any{"Name": c.policy}, "NetworkMode": c.on},
					"Mounts": []map[string]any{
						{"Type": "bind", "Source": "/etc/runpool", "Destination": "/config"},
						{"Type": "volume", "Name": "state", "Source": "/var/lib/docker/volumes/state/_data", "Destination": "/state"},
						{"Type": "tmpfs", "Destination": "/tmp"},
					},
				}, nil
			case "/images/" + imageID + "/json":
				return http.StatusOK, map[string]any{"Id": imageID, "RepoDigests": []string{"localhost:5000/copy@sha256:" + another, "registry.example/runpool@sha256:" + ours}}, nil
			}
			return said(http.StatusNotFound, "there is no "+r.URL.Path)
		})
		e.mounts = mounted(t, c.mounts...)
		self, err := e.Self(t.Context())
		if c.says != "" {
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%s: got %+v, %v; want an error that says %q", name, self, err, c.says)
			}
			continue
		}
		want := engine.Self{
			Container: ours, Returns: c.policy == "always", OnMachine: c.on == "host",
			Image:   engine.Image{ID: imageID, Digest: "sha256:" + ours}, // by the name that it was started by
			Folders: map[string]string{"/config": "/etc/runpool", "/state": "/var/lib/docker/volumes/state/_data"},
		}
		if err != nil || !reflect.DeepEqual(self, want) {
			t.Errorf("%s: got %+v, %v; want %+v", name, self, err, want)
		}
	}
}
