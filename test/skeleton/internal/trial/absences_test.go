// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"context"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

func TestEachWayIsTheOneThatItsLineNames(t *testing.T) {
	var asked, tried []string
	for _, one := range result.All() {
		if strings.Contains(one.Name, "live-restore") {
			asked = append(asked, one.Name)
		}
	}
	for _, one := range allAbsences {
		name := map[bool]string{false: "restart", true: "kill"}[one.killed] + "-live-restore-" + map[bool]string{false: "off", true: "on"}[one.live]
		if one.killed {
			name += "-" + one.policy
		} else if one.policy != always {
			t.Errorf("%s has the policy %s", one.line, one.policy)
		}
		if one.line != name {
			t.Errorf("%s is told as %s", name, one.line)
		}
		tried = append(tried, one.line)
	}
	slices.Sort(asked)
	slices.Sort(tried)
	if !slices.Equal(asked, tried) {
		t.Errorf("%q are asked for, and %q are tried", asked, tried)
	}
}

func TestAnAbsenceIsTriedWhole(t *testing.T) {
	way := absence{line: "a-way", killed: true, policy: always}
	volume := t.TempDir()
	one, asked := stage(t, map[string]string{
		"volume":                                volume,
		controller.Name(way.line, "controller"): "running" + after,
		stopped(way.line, always):               "running" + after,
		stopped(way.line, unlessStopped):        "exited" + before,
	})
	var until int
	synctest.Test(t, func(t *testing.T) {
		journal, _, err := controller.OpenJournal(filepath.Join(volume, controller.JournalName), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range []controller.Event{{What: controller.Sent}, ended(jobCode), {What: controller.Removed}, {What: controller.Done}} {
			if err := journal.Write(event); err != nil {
				t.Fatal(err)
			}
		}
		if err := journal.Close(); err != nil {
			t.Fatal(err)
		}
		ticks, err := result.Create(filepath.Join(volume, job.TickFile))
		if err != nil {
			t.Fatal(err)
		}
		for range firstTicks {
			if err := ticks.Write(job.Tick{At: time.Now(), Container: true, Outside: true}); err != nil {
				t.Fatal(err)
			}
		}
		if err := ticks.Close(); err != nil {
			t.Fatal(err)
		}
		seen, err := one.through(t.Context(), way, func(context.Context) error {
			until = len(asked())
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range []string{
			"Docker started the controller again; ",
			"of two containers that were stopped by hand, the one with always is running and the one with unless-stopped is exited; ",
			"the job lived to its end",
		} {
			if !strings.Contains(seen, part) {
				t.Errorf("%q does not say %q", seen, part)
			}
		}
	})
	// What was asked before Docker went away.
	first := asked()[:until]
	for _, policy := range policies {
		made := slices.IndexFunc(first, func(one string) bool {
			return strings.HasPrefix(one, "run ") && strings.Contains(one, "--name "+stopped(way.line, policy)+" ") && strings.Contains(one, "--restart "+policy+" ")
		})
		if halted := slices.Index(first, "stop --timeout 0 "+stopped(way.line, policy)); made < 0 || halted < made {
			t.Errorf("the one with %s was made and stopped at %d and %d of %q", policy, made, halted, first)
		}
	}
	if !slices.ContainsFunc(first, func(one string) bool {
		return strings.Contains(one, "--name "+controller.Name(way.line, "controller")+" ") && strings.Contains(one, "--restart "+way.policy+" ")
	}) {
		t.Errorf("the controller has not the policy of its way: %q", first)
	}
	if last := asked()[len(asked())-1]; last != "rm --force "+stopped(way.line, always)+" "+stopped(way.line, unlessStopped) {
		t.Errorf("the two containers are left: the last that was asked for is %q", last)
	}
}
