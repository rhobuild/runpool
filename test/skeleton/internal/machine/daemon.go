// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package machine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
)

// daemonFile is where Docker reads its settings, and unit its service.
const (
	daemonFile = "/etc/docker/daemon.json"
	unit       = "docker.service"
)

// backTime is how long the engine has to answer after it went away.
const backTime = 2 * time.Minute

// LiveRestore says to the engine whether containers outlive it, and starts it
// again so that it holds. What else the file says stays.
func (m Machine) LiveRestore(ctx context.Context, on bool) error {
	text, err := os.ReadFile(daemonFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	text, err = withLiveRestore(text, on)
	if err != nil {
		return fmt.Errorf("%s: %w", daemonFile, err)
	}
	if err := os.MkdirAll("/etc/docker", 0o755); err != nil {
		return err
	}
	if err := atomicfile.Replace(daemonFile, text, 0o644, -1, -1); err != nil {
		return err
	}
	if err := m.Restart(ctx); err != nil {
		return err
	}
	said, err := m.Docker(ctx, "info", "--format", "{{.LiveRestoreEnabled}}")
	if err == nil && said != fmt.Sprint(on) {
		err = fmt.Errorf("the engine says that live-restore is %s", said)
	}
	return err
}

func withLiveRestore(text []byte, on bool) ([]byte, error) {
	all := make(map[string]any)
	if len(strings.TrimSpace(string(text))) > 0 {
		if err := json.Unmarshal(text, &all); err != nil { //nolint:forbidigo // each field is kept, whatever its name
			return nil, err
		}
	}
	all["live-restore"] = on
	return json.MarshalIndent(all, "", "  ")
}

// Restart asks the service to start again, as an update of the package does,
// and waits until the engine answers.
func (m Machine) Restart(ctx context.Context) error {
	// systemd refuses a service that starts often in little time, as this
	// trial makes it do.
	if _, err := m.Do(ctx, "systemctl", "reset-failed", unit); err != nil {
		return err
	}
	if _, err := m.Do(ctx, "systemctl", "restart", unit); err != nil {
		return err
	}
	return m.answers(ctx)
}

// Kill ends the engine with no word of goodbye, as a fault of its own does,
// and waits until systemd has started it again and it answers.
func (m Machine) Kill(ctx context.Context) error {
	before, err := m.pid(ctx)
	if err != nil {
		return err
	}
	if _, err := m.Do(ctx, "systemctl", "kill", "--kill-whom=main", "--signal=KILL", unit); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, backTime)
	defer cancel()
	for {
		// The process is another one when the first is gone for sure.
		if now, err := m.pid(ctx); err == nil && now != before {
			return m.answers(ctx)
		}
		if err := Pause(ctx, 200*time.Millisecond); err != nil {
			return fmt.Errorf("nobody started the engine again: %w", err)
		}
	}
}

func (m Machine) pid(ctx context.Context) (string, error) {
	out, err := m.Do(ctx, "systemctl", "show", "--property=MainPID", "--value", unit)
	pid := strings.TrimSpace(out)
	if err == nil && (pid == "" || pid == "0") {
		err = errors.New("the engine does not run")
	}
	return pid, err
}

func (m Machine) answers(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, backTime)
	defer cancel()
	for {
		_, err := m.CheckEngine(ctx)
		if err == nil || Pause(ctx, 500*time.Millisecond) != nil {
			return err
		}
	}
}
