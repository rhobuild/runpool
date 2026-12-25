// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/machine"
)

// quiet is the same machine with no line for each thing that it is asked.
func (t *Trial) quiet() machine.Machine { return machine.Machine{Log: io.Discard} }

// lingerTime is how long the logs go on after the end of a job.
const lingerTime = 2 * time.Second

// keepLogs follows the logs of the containers of a job into its folder, from
// the moment that each is there: a job that ends takes its containers away.
// They are for a person who reads a failure. No line of the result is taken
// from them, so what is lost of them changes no answer.
func (t *Trial) keepLogs(ctx context.Context, job string) (end func()) {
	ctx, cancel := context.WithCancel(ctx)
	var following sync.WaitGroup
	for _, part := range []string{"capsule", "gateway", "controller"} {
		following.Go(func() {
			name := controller.Name(job, part)
			file, err := os.Create(filepath.Join(t.Output, job, part+".log"))
			if err != nil {
				return
			}
			defer func() { _ = file.Close() }()
			since := "0"
			for {
				if _, err := t.quiet().Docker(ctx, "inspect", name); err == nil {
					follow := exec.CommandContext(ctx, "docker", "logs", "--follow", "--timestamps", "--since", since, name)
					follow.Stdout, follow.Stderr = file, file
					_ = follow.Run() //nolint:errcheck // it ends with the container or with the engine, and is asked again
					since = time.Now().UTC().Format(time.RFC3339Nano)
				}
				if machine.Pause(ctx, 500*time.Millisecond) != nil {
					return // The job ended.
				}
			}
		})
	}
	return func() {
		_ = machine.Pause(ctx, lingerTime) //nolint:errcheck // stopped or not, the reading ends here
		cancel()
		following.Wait()
	}
}
