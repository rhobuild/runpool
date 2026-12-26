// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package machine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
	"github.com/rhobuild/runpool/v2/tools/again"
)

// EngineVersion is the engine that the trial runs on. The machines come with
// another one.
const EngineVersion = "29.10.2"

// Docker's own repository of packages, and the checksum of the key that signs
// it: apt trusts the key, so the key is not taken from the network unseen.
const (
	repository = "https://download.docker.com/linux/ubuntu"
	keySum     = "1500c1f56fa9e26b9b8f42452a553675796ade0807cdce11975eb98170b3a570"
	keyPath    = "/etc/apt/keyrings/docker.asc"
	listPath   = "/etc/apt/sources.list.d/docker.list"
)

// maxKey is more than a key has.
const maxKey = 64 << 10

// System is the Ubuntu of the machine.
type System struct {
	Version  string // As 24.04.
	Codename string // As noble.
}

// ReadSystem reads a text like /etc/os-release.
func ReadSystem(text string) (System, error) {
	values := make(map[string]string)
	for line := range strings.Lines(text) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		values[name] = strings.Trim(value, `"'`)
	}
	s := System{Version: values["VERSION_ID"], Codename: values["VERSION_CODENAME"]}
	if values["ID"] != "ubuntu" || s.Version == "" || s.Codename == "" {
		return System{}, fmt.Errorf("this is no Ubuntu that says its version: %q", values["PRETTY_NAME"])
	}
	return s, nil
}

// CurrentSystem reads the one of this machine.
func CurrentSystem() (System, error) {
	text, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return System{}, err
	}
	return ReadSystem(string(text))
}

// packages are the engine and its client by their exact version, in the form
// that Docker gives to the packages of each Ubuntu.
func (s System) packages() []string {
	version := "5:" + EngineVersion + "-1~ubuntu." + s.Version + "~" + s.Codename
	return []string{"docker-ce=" + version, "docker-ce-cli=" + version}
}

// Install puts the exact engine on the machine and asks it for its version.
func (m Machine) Install(ctx context.Context) error {
	system, err := CurrentSystem()
	if err != nil {
		return err
	}
	key, err := m.fetchKey(ctx, http.DefaultClient, repository+"/gpg", keySum)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o755); err != nil {
		return err
	}
	if err := atomicfile.Replace(keyPath, key, 0o644, -1, -1); err != nil {
		return err
	}
	list := fmt.Sprintf("deb [arch=%s signed-by=%s] %s %s stable\n", runtime.GOARCH, keyPath, repository, system.Codename)
	if err := atomicfile.Replace(listPath, []byte(list), 0o644, -1, -1); err != nil {
		return err
	}
	quiet := append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	if _, err := m.run(ctx, quiet, "apt-get", "update"); err != nil {
		return err
	}
	install := append([]string{"install", "--yes", "--allow-downgrades"}, system.packages()...)
	if _, err := m.run(ctx, quiet, "apt-get", install...); err != nil {
		return err
	}
	_, err = m.CheckEngine(ctx)
	return err
}

// CheckEngine asks the engine that answers for its version and architecture.
func (m Machine) CheckEngine(ctx context.Context) (string, error) {
	said, err := m.Docker(ctx, "version", "--format", "{{.Server.Version}} {{.Server.Arch}}")
	if err != nil {
		return "", err
	}
	if wanted := EngineVersion + " " + runtime.GOARCH; said != wanted {
		return "", fmt.Errorf("the engine says %q and not %q", said, wanted)
	}
	return said, nil
}

// fetchKey brings the key in three tries at most: it is no job's way out, and a server
// that is away for a moment says nothing of what the trial asks.
func (m Machine) fetchKey(ctx context.Context, client *http.Client, address, sum string) (key []byte, err error) {
	err = again.Do(ctx, m.tell, func(ctx context.Context) error {
		key, err = download(ctx, client, address, sum)
		return err
	})
	return key, err
}

func download(ctx context.Context, client *http.Client, address, sum string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	answer, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = answer.Body.Close() }() // The checksum judges what was read.
	key, err := io.ReadAll(io.LimitReader(answer.Body, maxKey))
	if err != nil {
		return nil, err
	}
	if got := sha256.Sum256(key); hex.EncodeToString(got[:]) != sum {
		return nil, fmt.Errorf("the key of %s is not the one that is known: %s, %x", address, answer.Status, got)
	}
	return key, nil
}
