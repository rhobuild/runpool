// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// set gives the Docker of this machine a setting until the test ends. It starts again for it,
// so nothing is beside a test that does this.
func set(t *testing.T, key string, value any) {
	t.Helper()
	const file = "/etc/docker/daemon.json"
	was, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]any{}
	if err := json.Unmarshal(was, &all); err != nil {
		t.Fatal(err)
	}
	all[key] = value
	is, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	write := func(text []byte) error {
		_, err := root(string(text), "tee", file)
		return errors.Join(err, restart())
	}
	t.Cleanup(func() {
		if err := write(was); err != nil {
			t.Error(err)
		}
	})
	if err := write(is); err != nil {
		t.Fatal(err)
	}
}

// restart starts Docker again, as an update of it does, and waits until it is ready. systemd
// refuses a service that starts often in little time, unless it is told to forget that, and
// it waits for this one without end. The limit is of root, since nobody else may end sudo.
func restart() error {
	const service = "docker.service"
	_, forgets := root("", "systemctl", "reset-failed", service)
	_, err := root("", "timeout", "60", "systemctl", "restart", service)
	if err != nil {
		// The machine is thrown away, and its journal with it.
		said, unread := root("", "journalctl", "--unit="+service, "--lines=40", "--output=cat", "--no-pager")
		err = errors.Join(fmt.Errorf("%w\n%s", err, said), unread)
	}
	return errors.Join(forgets, err)
}

// waits is a job that ends well once Docker is back, if it still has its way out and a Docker
// of its own.
const waits = `until [ -e /tmp/back ]; do sleep 0.1; done
/prober fetch ` + open + `:443 give 8388608 && docker version && exit 43
`

// Docker starts again beside a job and beside a capsule that no credential reaches. With
// live-restore both go on: the job does the rest of its work, and the time of the other ends
// it, since nobody closes its input. Without it Docker ends both. The controller asks once
// more until it knows how the job ended.
func TestDockerStartsAgainBesideAJob(t *testing.T) {
	images(t)
	for named, test := range map[string]struct {
		outlives bool
		code     int
	}{"ends": {false, 128 + int(syscall.SIGTERM)}, "goes-on": {true, 43}} {
		t.Run(named, func(t *testing.T) {
			set(t, "live-restore", test.outlives)
			g := newGround(t)
			m := g.maker(t)
			job := g.work(t, m, "beside", g.worker(t, map[string]string{"home/runner/run.sh": runSh, "steps": waits}))
			life, enough := context.WithTimeout(t.Context(), soon)
			defer enough()
			works, over := make(chan struct{}), make(chan struct{})
			var hears told
			var state engine.State
			var err error
			go func() {
				defer close(over)
				state, err = m.Run(life, job, func(context.Context, string) (secret.Text, error) { return secret.Hide("mark"), nil },
					hears.tell(func() { close(works) }))
			}()
			select {
			case <-works:
			case <-over:
				t.Fatalf("the job never began: %+v, %v", state, err)
			}
			// Docker is away for some six seconds, five of them for the calls that are open.
			alone := start(t, g.job, with(t, g.files, runpools), func(o *protocol.Order) { o.Wait = 30 })
			alone.ready(t)
			ready := time.Now()
			if err := restart(); err != nil {
				t.Fatal(err)
			}
			if running := ask(t, "", "inspect", "--format", "{{.State.Running}}", alone.name); running != strconv.FormatBool(test.outlives) {
				t.Errorf("%s after it was ready Docker is back, and what waits for a credential runs: %s", time.Since(ready).Round(time.Second), running)
			}
			if test.outlives {
				ask(t, "", "exec", "runpool-"+g.instance+"-beside-"+string(engine.PartCapsule), "touch", "/tmp/back")
			}
			got, log := alone.ends(t), alone.log(t)
			if got != protocol.NoRunner || test.outlives && !strings.Contains(log, "no credential came: it had 30s") {
				t.Errorf("with no credential it ended with %d, and its log is\n%s", got, log)
			}
			<-over
			if err != nil || state.Code != test.code {
				_, trouble := hears.heard()
				t.Errorf("the job ended with %+v, %v; want the code %d. The trouble was: %v", state, err, test.code, trouble)
			}
		})
	}
}
