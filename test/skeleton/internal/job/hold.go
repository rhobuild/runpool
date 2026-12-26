// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package job

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

// TickFile is the file of the ticks in the lane.
const TickFile = "ticks.jsonl"

// Tick is one second in the life of a job that is held.
type Tick struct {
	At time.Time `json:"at"`
	// Container says that the container inside runs, and Outside that the
	// internet was reached through the gateway.
	Container bool `json:"container"`
	Outside   bool `json:"outside"`
}

// outside is what a tick asks for, by its name: the name and the way are both
// the gateway's.
const outside = "github.com:443"

// tickTime is how long the two questions of a tick may take.
const tickTime = 3 * time.Second

// hold starts a container and tells each second, for some seconds, whether
// it and the way out are there. The file is made sure of at each tick, since
// the end of this job may come at any of them.
func (b *bench) hold(ctx context.Context, seconds int) error {
	if _, err := b.docker(ctx, "run", "--detach", "--name", "held", Busybox, "sleep", "3600"); err != nil {
		return err
	}
	file, err := result.Create(filepath.Join(Folder, TickFile))
	if err != nil {
		return err
	}
	each := time.NewTicker(time.Second)
	defer each.Stop()
	end := time.Now().Add(time.Duration(seconds) * time.Second)
	for time.Now().Before(end) {
		if err := file.Write(b.tick(ctx)); err != nil {
			return errors.Join(err, file.Close())
		}
		<-each.C
	}
	return file.Close()
}

func (b *bench) tick(ctx context.Context) Tick {
	ctx, cancel := context.WithTimeout(ctx, tickTime)
	defer cancel()
	tick := Tick{At: time.Now().UTC()}
	running, err := b.docker(ctx, "inspect", "--format", "{{.State.Running}}", "held")
	tick.Container = err == nil && running == "true"
	line, err := new(net.Dialer).DialContext(ctx, "tcp", outside)
	if err == nil {
		tick.Outside = true
		_ = line.Close() // That it opened is the answer.
	}
	return tick
}
