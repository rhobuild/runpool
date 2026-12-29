// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// TestAControllerWithNoSetIsAlive: it has its signs, and none says that something fails.
func TestAControllerWithNoSetIsAlive(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b := s.begin().keep()
		b.signs.Go(func() { b.Beats.Run(b.inside) })
		for range 20 {
			s.pass(time.Minute)
			for _, loop := range []state.LoopName{state.LoopSessions, state.LoopCount} {
				if now := s.sign(loop); time.Since(now.LastHeartbeatAt) >= state.Silence || now.Error != "" {
					s.Fatalf("the sign of %s is %s old and says %q", loop, time.Since(now.LastHeartbeatAt), now.Error)
				}
			}
		}
		b.leave()
	})
}

// TestTheSignOfTheSessionsSaysWhatGitHubRefuses in no more than the rows of its sets, until it does no
// more. It would else be told by two names.
func TestTheSignOfTheSessionsSaysWhatGitHubRefuses(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, linux, java := s.begin(sized("linux", 1), sized("java", 1)), s.serving("linux"), s.serving("java")
		b.signs.Go(func() { b.Beats.Run(b.inside) })
		b.Serve(linux)
		b.Serve(java)
		mend := s.github.Break(simulator.Poll, simulator.Always(http.StatusBadGateway))
		s.pass(5 * time.Minute)
		for _, r := range []scalesets.Row{linux, java} {
			if why := s.knows(set{id: r.ID}).Set.SessionError; !strings.HasPrefix(why, "wait for a message: ") {
				s.Errorf("while GitHub refuses each poll the row of %s says %q", r.Name, why)
			}
		}
		if why := s.sign(state.LoopSessions).Error; why != "" {
			s.Errorf("a row says what fails, and the sign %q", why)
		}
		mend()
		s.pass(10 * time.Minute)
		for _, r := range []scalesets.Row{linux, java} {
			if why := s.knows(set{id: r.ID}).Set.SessionError; why != "" {
				s.Errorf("after that the row of %s says %q", r.Name, why)
			}
		}
		b.leave()
	})
}

// TestAListenerWhoHangsEndsTheController, or his set would get no job until somebody looks. The line of
// the log that never ends is named beside him, since it may as well be of somebody who has no passes.
func TestAListenerWhoHangsEndsTheController(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		mended := make(chan struct{})
		s.log = slog.New(slow{s.log.Handler(), make(chan string), mended})
		b, r := s.begin(sized("linux", 1)), s.serving("linux")
		s.github.Break(simulator.Open, simulator.Times(1, http.StatusNotImplemented)) // He logs that, and hangs there.
		began := time.Now()
		b.Serve(r)
		s.endsBy(b.stood, began, "the scale set "+r.Name+", nor in a line of the log")
		close(mended)
		b.kill()
	})
}
