// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bufio"
	"context"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// guide is the gateway of a job.
func guide(ctx context.Context, p enginetest.Process) int {
	if _, err := bufio.NewReader(p.In).ReadBytes('\n'); err != nil {
		return 1
	}
	if protocol.Say(p.Out, protocol.Word{Word: protocol.Ready, Policy: gateway.PolicyVersion}) != nil {
		return 1
	}
	<-ctx.Done()
	return 0
}

// helper is the one of a capsule, whose runner is a program of the simulated GitHub.
func (s *stand) helper(ctx context.Context, p enginetest.Process) int {
	say := func(w protocol.Word) {
		if err := protocol.Say(p.Out, w); err != nil {
			s.Error(err)
		}
	}
	select {
	case <-time.After(s.slow):
	case <-ctx.Done():
		return 1
	}
	say(protocol.Word{Word: protocol.Ready, Runner: "2.339.1"})
	line, err := bufio.NewReader(p.In).ReadString('\n')
	if err != nil {
		return protocol.NoRunner
	}
	for _, r := range s.rows() { // what is written when a credential arrives
		s.mu.Lock()
		s.states = append(s.states, r.State)
		s.mu.Unlock()
	}
	runner, err := s.github.StartRunner(strings.TrimSpace(line))
	if err != nil || s.broken {
		return protocol.NoRunner
	}
	busy, done := runner.Busy(), runner.Done()
	var word, over <-chan time.Time
	for {
		select {
		case <-busy:
			busy, word = nil, time.After(s.lag)
		case <-word:
			say(protocol.Word{Word: protocol.Busy})
			word = time.After(time.Minute)
		case <-done:
			if s.stays == 0 {
				return 0
			}
			done, over = nil, time.After(s.stays)
		case <-over:
			return 0
		case <-p.Stop:
			runner.Stop()
			return stopped
		case <-ctx.Done():
			runner.Stop()
			return 1
		}
	}
}
