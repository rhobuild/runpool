// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"context"
	"fmt"
	"strings"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
)

// policies are those of the two containers that are stopped by hand, in the order
// in which they are told.
var policies = []string{always, unlessStopped}

func stopped(line, policy string) string { return controller.Name(line, "stopped-"+policy) }

// stopTwo makes a container with each policy and stops both, as an operator
// stops his controller.
func (t *Trial) stopTwo(ctx context.Context, line string) error {
	for _, policy := range policies {
		for _, arguments := range [][]string{
			{
				"run", "--detach", "--name", stopped(line, policy), "--label", ownLabel, "--restart", policy,
				"--network", "none", "--entrypoint", "sleep", runnerImage, "infinity",
			},
			{"stop", "--timeout", "0", stopped(line, policy)},
		} {
			if _, err := t.Docker(ctx, arguments...); err != nil {
				return err
			}
		}
	}
	return nil
}

// lookAtTwo tells how the two are once Docker came back.
func (t *Trial) lookAtTwo(ctx context.Context, line string) (string, error) {
	var said []string
	for _, policy := range policies {
		now, err := t.stateOf(ctx, stopped(line, policy))
		if err != nil {
			return "", err
		}
		said = append(said, fmt.Sprintf("with %s is %s", policy, now.status))
	}
	return "of two containers that were stopped by hand, the one " + strings.Join(said, " and the one "), nil
}

func (t *Trial) dropTwo(ctx context.Context, line string) error {
	_, err := t.Docker(ctx, "rm", "--force", stopped(line, always), stopped(line, unlessStopped))
	return err
}
