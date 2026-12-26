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
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/machine"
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

func TestDockerGoesAwayAsTheWaySays(t *testing.T) {
	for killed, want := range map[bool]string{false: "restart docker.service", true: "kill --kill-whom=main --signal=KILL docker.service"} {
		one, asked := stage(t, map[string]string{"show": "4711"})
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if err := one.away(absence{killed: killed})(ctx); err == nil {
				t.Error("an engine that never comes back is told as one that did")
			}
		})
		done := slices.DeleteFunc(asked(), func(one string) bool {
			return !strings.HasPrefix(one, "restart ") && !strings.HasPrefix(one, "kill ")
		})
		if !slices.Equal(done, []string{want}) {
			t.Errorf("killed %v: %q", killed, done)
		}
	}
}

func TestAWayThatFailedIsNotJudged(t *testing.T) {
	way := absence{line: "a-way"}
	if line := way.answer("it came back", nil); line != (result.Line{Name: "a-way", Answer: result.Told, Detail: "it came back"}) {
		t.Errorf("%v", line)
	}
	if line := way.answer("it came back", errors.New("then it fell")); line != (result.Line{Name: "a-way", Answer: result.Unjudged, Detail: "it came back; then it fell"}) {
		t.Errorf("%v", line)
	}
}

// cut takes Docker away for two seconds in the middle of a job that ends well.
// What Docker says of each container changes two seconds after it is back, so it
// has to be waited for. It gives what was seen, and what Docker was asked for
// until it went. A wait for what never comes fails the test.
func cut(t *testing.T, one *Trial, asked func() []string, way absence, change map[string]string) (seen string, until []string, err error) {
	t.Helper()
	folder, volume := os.Getenv("TRIAL_TEST_DOCKER"), t.TempDir()
	says := map[string]string{
		"volume":                                volume,
		controller.Name(way.line, "controller"): "running" + before,
		stopped(way.line, always):               "exited" + before,
		stopped(way.line, unlessStopped):        "exited" + before,
	}
	answer(t, folder, says)
	maps.Copy(says, change)
	// A folder in the place of a log ends the reading of it. The three would start
	// twelve processes in each second, and a test of its own tries them.
	for _, part := range []string{"capsule", "gateway", "controller"} {
		if err := os.MkdirAll(filepath.Join(one.Output, way.line, part+".log"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		journal, _, openErr := controller.OpenJournal(filepath.Join(volume, controller.JournalName), io.Discard)
		if openErr != nil {
			t.Fatal(openErr)
		}
		ticks, openErr := result.Create(filepath.Join(volume, job.TickFile))
		if openErr != nil {
			t.Fatal(openErr)
		}
		ctx, cancel := context.WithTimeout(t.Context(), shortTime)
		defer cancel()
		time.AfterFunc(4*time.Second-time.Millisecond, func() { answer(t, folder, says) })
		var failures []error
		for _, event := range []controller.Event{{What: controller.Sent}, ended(jobCode), {What: controller.Removed}, {What: controller.Done}} {
			failures = append(failures, journal.Write(event))
		}
		for range firstTicks {
			failures = append(failures, ticks.Write(job.Tick{At: time.Now(), Container: true, Outside: true}))
		}
		if err := errors.Join(append(failures, journal.Close(), ticks.Close())...); err != nil {
			t.Fatal(err)
		}
		seen, err = one.through(ctx, way, func(ctx context.Context) error {
			until = asked()
			return machine.Pause(ctx, 2*time.Second)
		})
		if ctx.Err() != nil {
			t.Errorf("the trial still waits after %s: %v", shortTime, err)
		}
	})
	return seen, until, err
}

func TestAnAbsenceIsTriedWhole(t *testing.T) {
	way := absence{line: "a-way", killed: true, policy: always}
	one, asked := stage(t, nil)
	seen, first, err := cut(t, one, asked, way, map[string]string{
		controller.Name(way.line, "controller"): "running" + after,
		stopped(way.line, always):               "running" + after,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{
		"Docker started the controller again; ",
		"of two containers that were stopped by hand, the one with always is running and the one with unless-stopped is exited; ",
		"the job lived to its end: the engine was away for 2s",
	} {
		if !strings.Contains(seen, part) {
			t.Errorf("%q does not say %q", seen, part)
		}
	}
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

func TestTheSocketOfAControllerThatLivedIsLookedFor(t *testing.T) {
	way := absence{line: "a-way", live: true, policy: always}
	one, asked := stage(t, nil)
	seen, _, err := cut(t, one, asked, way, nil)
	if err == nil || !strings.Contains(err.Error(), filepath.Join("/proc", "4194305", "root")) || !strings.HasPrefix(seen, "the controller ran on; of two containers") {
		t.Errorf("%q, %v", seen, err)
	}
}

func TestAStoppedContainerThatIsNotThereIsNoAnswer(t *testing.T) {
	way := absence{line: "a-way", killed: true, policy: always}
	one, asked := stage(t, nil)
	seen, _, err := cut(t, one, asked, way, map[string]string{
		controller.Name(way.line, "controller"): "running" + after,
		stopped(way.line, unlessStopped):        "",
	})
	if err == nil || seen != "Docker started the controller again" {
		t.Errorf("%q, %v", seen, err)
	}
}
