// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/machine"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

// capsuleTime is what a capsule takes until it is ready, after its gateway is.
const capsuleTime = time.Second

func TestACapsuleWithNoCredentialIsAskedThroughARestart(t *testing.T) {
	itself, name := []controller.Event{ended(protocol.NoRunner)}, controller.Name(result.NoOrderAway, "controller")
	for title, test := range map[string]struct {
		docker map[string]string // what it answers of its own
		away   time.Duration
		fails  error // of the way in which Docker goes
		silent bool  // it is never ready
		tells  []controller.Event
		at     time.Duration // of what it tells, after the capsule is ready
		answer string
	}{
		"it ends by itself":               {away: 2 * time.Second, tells: itself, at: time.Minute, answer: result.Yes},
		"it ends with the code of a stop": {away: 2 * time.Second, tells: []controller.Event{ended(143)}, at: time.Minute, answer: result.No},
		"its input is closed":             {away: 2 * time.Second, tells: itself, at: 3 * time.Second, answer: result.No},
		// The controller hears of the end from the Docker that is back.
		"it ends while Docker is away":     {away: 80 * time.Second, tells: itself, at: 81 * time.Second, answer: result.Unjudged},
		"it is never ready":                {silent: true, tells: itself, at: 3 * time.Second, answer: result.Unjudged},
		"Docker does not go away in order": {fails: errors.New("systemd refuses"), tells: itself, at: time.Minute, answer: result.Unjudged},
		"its controller does not start":    {docker: map[string]string{"run": refused}, answer: result.Unjudged},
		"its controller begins again": {away: 2 * time.Second, tells: []controller.Event{
			{What: controller.Resumed}, {What: controller.Failed, Detail: "the credential was never sent"},
		}, at: 3 * time.Second, answer: result.Unjudged},
		"its controller stays after the end":    {docker: map[string]string{"rm": refused}, away: 2 * time.Second, tells: itself, at: time.Minute, answer: result.Unjudged},
		"the socket of one that ran on is lost": {docker: map[string]string{name: "running" + before}, away: 2 * time.Second, tells: itself, at: time.Minute, answer: result.Unjudged},
	} {
		t.Run(title, func(t *testing.T) {
			volume := t.TempDir()
			says := map[string]string{"volume": volume, name: "running" + after}
			maps.Copy(says, test.docker)
			one, _ := stage(t, says)
			// A folder in the place of a log ends the reading of it.
			for _, part := range []string{"capsule", "gateway", "controller"} {
				if err := os.MkdirAll(filepath.Join(one.Output, result.NoOrderAway, part+".log"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			synctest.Test(t, func(t *testing.T) {
				journal, _, err := controller.OpenJournal(filepath.Join(volume, controller.JournalName), io.Discard)
				if err != nil {
					t.Fatal(err)
				}
				defer journal.Close()
				tell := func(events ...controller.Event) {
					for _, event := range events {
						if err := journal.Write(event); err != nil {
							t.Error(err)
						}
					}
				}
				began := time.Now()
				tell(isReady(gateway), made)
				ready := time.AfterFunc(capsuleTime, func() {
					if !test.silent {
						tell(isReady(capsule))
					}
				})
				defer ready.Stop()
				last := time.AfterFunc(capsuleTime+test.at, func() {
					tell(append(slices.Clone(test.tells), controller.Event{What: controller.Removed}, controller.Event{What: controller.Done})...)
				})
				defer last.Stop()
				seen, err := one.silentThrough(t.Context(), func(ctx context.Context) error {
					if early := capsuleTime - time.Since(began); early > 0 {
						t.Errorf("Docker went away %s before the capsule was ready", early)
					}
					return errors.Join(machine.Pause(ctx, test.away), test.fails)
				})
				if got := result.Of(result.NoOrderAway, seen, err); got.Answer != test.answer {
					t.Errorf("%+v", got)
				}
			})
		})
	}
}
