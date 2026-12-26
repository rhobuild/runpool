// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/check/again"
	"github.com/rhobuild/runpool/v2/check/cell"
)

// containerd is the version of containerd.io, which brings runc. It is asked for
// too, or apt would leave whatever the machine has.
const containerd = "2.4.3"

// Docker's own repository of packages, and the checksum of the key that signs it.
// apt trusts what the key signs, so the key is not taken unseen.
const (
	repository = "https://download.docker.com/linux/ubuntu"
	keySum     = "1500c1f56fa9e26b9b8f42452a553675796ade0807cdce11975eb98170b3a570"
	keyFile    = "/etc/apt/keyrings/docker.asc"
	listFile   = "/etc/apt/sources.list.d/docker.list"
)

// The settings of the engine and its service.
const (
	settingsFile = "/etc/docker/daemon.json"
	service      = "docker.service"
)

const (
	// tryLimit ends a try to bring the packages, so that the next one comes.
	tryLimit = 90 * time.Second
	// startLimit ends the wait for an engine that is not ready. It is ready in a
	// few seconds, and systemd would wait for it with no limit.
	startLimit = time.Minute
)

// install takes the engine of the machine out of its place. All that comes from
// outside is brought first, with three tries. The rest has one, since what fails
// there fails for a reason that a second try would hide.
func (m machine) install(ctx context.Context, named cell.Cell) error {
	system, err := m.release()
	if err != nil {
		return err
	}
	packages := system.packages(named.Engine)
	tell := func(why string) { _, _ = fmt.Fprintln(m.log, why) } // the last try says it too
	err = again.Do(ctx, tell, func(ctx context.Context) error {
		ctx, cancel := context.WithTimeoutCause(ctx, tryLimit, fmt.Errorf("the limit of %s ended", tryLimit))
		defer cancel()
		return m.bring(ctx, system, packages)
	})
	if err != nil {
		return err
	}
	// Before the packages, since they start the engine.
	settings, err := settingsOf(named.Store)
	if err != nil {
		return err
	}
	if err := m.write(settingsFile, settings); err != nil {
		return err
	}
	if err := m.do(ctx, "apt-get", apt("--no-download", packages)...); err != nil {
		return err
	}
	return m.restart(ctx)
}

// packages are the engine, its client and containerd by their exact versions, in
// the form that Docker gives to those of each Ubuntu.
func (u ubuntu) packages(engine string) []string {
	build := "-1~ubuntu." + u.version + "~" + u.codename
	return []string{"docker-ce=5:" + engine + build, "docker-ce-cli=5:" + engine + build, "containerd.io=" + containerd + build}
}

// apt gives the words by which apt-get installs packages. The machine may have a
// newer one than the name says. What Docker recommends beside them has no version
// here, so it stays as the machine has it.
func apt(how string, packages []string) []string {
	return slices.Concat([]string{"--quiet", "--yes", "--allow-downgrades", "--no-install-recommends", how, "install"}, packages)
}

// bring puts the packages on the disk and installs nothing.
func (m machine) bring(ctx context.Context, system ubuntu, packages []string) error {
	key, err := m.key(ctx)
	if err != nil {
		return err
	}
	if err := m.write(keyFile, key); err != nil {
		return err
	}
	list := fmt.Sprintf("deb [arch=%s signed-by=%s] %s %s stable\n", runtime.GOARCH, keyFile, repository, system.codename)
	if err := m.write(listFile, []byte(list)); err != nil {
		return err
	}
	// The download is what judges. An update may end well though it did not reach
	// Docker's repository, or fail for another one that has none of these packages.
	updated := m.do(ctx, "apt-get", "--quiet", "update")
	if err := m.do(ctx, "apt-get", apt("--download-only", packages)...); err != nil {
		return errors.Join(updated, err)
	}
	return nil
}

// settingsOf writes daemon.json whole, so that nothing which the machine had says
// what the engine is. The folder of the data is a new one, since an engine may be
// older than the one that wrote in the folder of the machine. It does not move what
// the store of containerd keeps: that is in containerd's own folder, and the images
// that the machine brought stay in it.
func settingsOf(store string) ([]byte, error) {
	settings := map[string]any{
		"data-root": "/var/lib/docker-cell",
		"features":  map[string]bool{"containerd-snapshotter": store == "containerd"},
	}
	if store != "containerd" {
		settings["storage-driver"] = store
	}
	return json.Marshal(settings)
}

// restart starts the engine with its settings, and waits until it is ready. apt
// starts it only when a package changes, and does not say when that fails.
func (m machine) restart(ctx context.Context) error {
	// systemd refuses a service that starts often in little time.
	if err := m.do(ctx, "systemctl", "reset-failed", service); err != nil {
		return err
	}
	limited, cancel := context.WithTimeoutCause(ctx, startLimit, fmt.Errorf("it is not ready after %s", startLimit))
	defer cancel()
	err := m.do(limited, "systemctl", "restart", service)
	if err != nil {
		// The machine is thrown away, and its journal with it.
		err = errors.Join(err, m.do(ctx, "journalctl", "--unit="+service, "--lines=40", "--output=cat", "--no-pager"))
	}
	return err
}

// dockerKey brings the key that signs the repository.
func dockerKey(ctx context.Context) ([]byte, error) { return fetch(ctx, repository+"/gpg", keySum) }

// maxKey is more than a key has.
const maxKey = 64 << 10

// fetch brings a small file, and refuses any other than the one of the checksum.
func fetch(ctx context.Context, address, sum string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer answer.Body.Close()
	body, err := io.ReadAll(io.LimitReader(answer.Body, maxKey))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", address, err)
	}
	if got := sha256.Sum256(body); hex.EncodeToString(got[:]) != sum {
		return nil, fmt.Errorf("%s gives another file than the known one: %s, with the checksum %x", address, answer.Status, got)
	}
	return body, nil
}
