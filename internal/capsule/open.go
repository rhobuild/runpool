// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"context"
	"fmt"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// Helper is the program of Runpool in the image of a Maker, which starts each gateway.
const Helper = "/" + helperFile

// Open makes the network of a job and its gateway as Run does, with nothing else on it, and comes back
// once the policy of the job is in force. named tells its names from those of another network of the
// same runner. Whatever the answer is, what it made is still there, and Remove takes it away.
func (m Maker) Open(ctx context.Context, j Job, named string) (engine.JobNetwork, error) {
	ctx, enough := context.WithTimeoutCause(ctx, readyTime, fmt.Errorf("it was not ready in %s", readyTime))
	defer enough() // Nobody hears the gateway after this call.
	guide := m.gateway(j)
	guide.Name += "-" + named
	network, err := m.Engine.OpenJobNetwork(ctx, j.Uplink, guide)
	if err != nil {
		return engine.JobNetwork{}, fmt.Errorf("the network of the job: %w", err)
	}
	// What keeps a gateway from being ready is in the error, and what else is told of one is of a job.
	if _, err := m.route(ctx, ctx, j, network, Tell{Busy: func() {}, Trouble: func(error) {}}); err != nil {
		return engine.JobNetwork{}, err
	}
	return network, nil
}
