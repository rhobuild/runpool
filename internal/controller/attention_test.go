// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

const (
	acme, other = "https://github.com/acme/app", "https://github.com/other"
	toolsImage  = "ghcr.io/acme/tools:3"
	unsaid      = -1 // the state does not say since when
)

// noon is when the readings of these tests are made, and ago is a moment before it.
var noon = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) time.Time { return noon.Add(-d) }

// idle is what the state has of a machine that serves two addresses and has nothing to do. Its loops
// give their sign just as it is read.
func idle() Seen {
	s := Seen{At: noon, Host: state.Host{ControllerHeardSince: ago(30 * day), Admission: state.Admission{State: state.AdmissionOpen, ChangedAt: ago(30 * day)}}}
	for _, name := range []state.LoopName{state.LoopSessions, state.LoopCount, state.LoopDisk, state.LoopNetwork, state.LoopRunner} {
		s.Loops = append(s.Loops, state.Loop{Name: name, LastHeartbeatAt: noon})
	}
	for i, url := range []string{acme, acme, other} {
		profile := []string{"small", "large", "small"}[i]
		s.Sets = append(s.Sets, state.ScaleSet{Name: fmt.Sprintf("%s-%d", profile, i+1), Profile: profile, Target: state.Target{Server: "github.com", URL: url},
			State: state.ScaleSetServing, StateChangedAt: ago(30 * day), LastContactAt: ago(50 * time.Second)})
	}
	for _, reference := range []string{java, toolsImage} {
		s.Images = append(s.Images, state.Image{Reference: reference, RunnerVersion: "2.340.0", State: state.ImageCurrent, StateChangedAt: ago(30 * day)})
	}
	return s
}

// brief gives each thing by its code and whom it is about.
func brief(all []Attention) (names []string) {
	for _, one := range all {
		names = append(names, strings.TrimSpace(one.Code+" "+one.About))
	}
	return names
}

type change = func(s *Seen)

func errorOf(code string, since time.Duration) state.ErrorInfo {
	return state.ErrorInfo{Code: code, Message: "why", Since: ago(since)}
}

func heard(since time.Duration) change {
	return func(s *Seen) { s.Host.ControllerHeardSince = ago(since) }
}

func shut(code string, since time.Duration) change {
	return func(s *Seen) {
		s.Host.Admission = state.Admission{State: state.AdmissionClosed, Code: code, Message: "why", ChangedAt: ago(since)}
	}
}

// lastSign is when these loops gave their last sign, or all when it names none, and why they failed.
func lastSign(since time.Duration, failed string, loops ...state.LoopName) change {
	return func(s *Seen) {
		for i, one := range s.Loops {
			if len(loops) == 0 || slices.Contains(loops, one.Name) {
				s.Loops[i] = state.Loop{Name: one.Name, LastHeartbeatAt: ago(since), Error: failed, ErrorSince: ago(time.Hour)}
			}
		}
	}
}

func onSet(i int, does func(one *state.ScaleSet)) change { return func(s *Seen) { does(&s.Sets[i]) } }

func setFails(i int, code string, since time.Duration) change {
	return onSet(i, func(one *state.ScaleSet) { one.ErrorInfo = errorOf(code, since) })
}

func setIs(i int, in state.ScaleSetState) change {
	return onSet(i, func(one *state.ScaleSet) { one.State = in })
}

// setSilent is a session with no answer for some time, and what fails in it when something does.
func setSilent(i int, why string, since time.Duration) change {
	return onSet(i, func(one *state.ScaleSet) {
		one.LastContactAt, one.SessionError, one.SessionChangedAt = ago(since), why, ago(since)
	})
}

// loud is an address that another entry writes in capitals.
func loud(i int) change {
	return onSet(i, func(one *state.ScaleSet) { one.Target.URL = strings.ToUpper(one.Target.URL) })
}

func answersFor(i int, since time.Duration) change {
	return onSet(i, func(one *state.ScaleSet) { one.SessionChangedAt = ago(since) })
}

func unserved(url, group, code string) change {
	return func(s *Seen) {
		s.Host.UnservedTargets = append(s.Host.UnservedTargets, state.UnservedTarget{URL: url, RunnerGroup: group, ErrorInfo: errorOf(code, time.Hour)})
	}
}

// startsFail are those of runners that failed, up to a try that was due some time ago.
func startsFail(due time.Duration) change {
	return onSet(0, func(one *state.ScaleSet) {
		one.ConsecutiveStartFailures, one.StartFailingSince, one.StartRetryAt = 3, ago(due+time.Hour), ago(due)
	})
}

// inVain are runners that took no job for an hour, and say so for some time more.
func inVain(until time.Duration) change {
	return onSet(0, func(one *state.ScaleSet) {
		one.RunnerError, one.RunnerErrorSince, one.RunnerErrorUntil = "why", ago(time.Hour), ago(-until)
	})
}

func imageIs(reference string, in state.ImageState, code string, since time.Duration) change {
	return func(s *Seen) {
		one := state.Image{Reference: reference, State: in, StateChangedAt: ago(since)}
		if code != "" {
			one.ErrorInfo = errorOf(code, since)
		}
		s.Images = append(s.Images, one)
	}
}

// waitForDisk are some images of which none is pulled while the disks are low.
func waitForDisk(n int) change {
	return func(s *Seen) {
		for i := range n {
			imageIs(fmt.Sprint(i+1), state.ImageCandidate, "disk_low", 0)(s)
		}
	}
}

// runnerEnds is when GitHub gives the first image no more jobs, and next is another one with a runner of its own.
func runnerEnds(in time.Duration) change {
	return func(s *Seen) {
		s.Images[0].RunnerEOLAt, s.Images[0].RunnerEOLSource = noon.Add(in), state.EOLFromRunpool
	}
}

func nextHas(version string) change {
	return func(s *Seen) {
		s.Images = append(s.Images, state.Image{Reference: java, RunnerVersion: version, State: state.ImageCandidate, StateChangedAt: ago(time.Minute)})
	}
}

// runnerIs is one of an hour ago that has all day for its job.
func runnerIs(in state.RunnerState, does func(one *state.Runner)) change {
	return func(s *Seen) {
		one := state.Runner{Name: "one", ScaleSetID: 1, State: in, CreatedAt: ago(time.Hour), StopDueAt: ago(-day)}
		does(&one)
		s.Runners = append(s.Runners, one)
	}
}

func gatewayFails(in state.RunnerState, why string, since time.Duration) change {
	return runnerIs(in, func(one *state.Runner) {
		one.FinishedAt, one.GatewayError, one.GatewayErrorSince = noon, why, ago(since)
	})
}

type changes = []change

// look is what the state has, and what it tells.
type look struct {
	stopped bool // no controller runs
	is      changes
	told    string
	says    string        // in the text of the first
	since   time.Duration // how old the first is, where that is not plain
}

func areTold(t *testing.T, all map[string]look) {
	t.Helper()
	for name, c := range all {
		s := idle()
		for _, does := range c.is {
			does(&s)
		}
		all := s.Attention(!c.stopped)
		if have := strings.Join(brief(all), "; "); have != c.told {
			t.Errorf("%s: it tells %q; want %q", name, have, c.told)
		} else if len(all) > 0 {
			first, since := all[0], ago(c.since)
			if c.since == unsaid {
				since = time.Time{}
			}
			if !strings.Contains(first.Message, c.says) || c.since != 0 && !first.Since.Equal(since) {
				t.Errorf("%s: it says %q since %s; want %q since %s", name, first.Message, first.Since, c.says, since)
			}
		}
	}
}

// TestWhatAReadingTells has what is told once, in time, and by the name of whom it is about, where no
// outage of TestAnOutageHasOneName shows it.
func TestWhatAReadingTells(t *testing.T) {
	t.Parallel()
	const minute, week = time.Minute, 7 * day
	gone := lastSign(5*time.Hour, "it fails")
	areTold(t, map[string]look{
		"a loop has stopped":    {is: changes{lastSign(4*minute, "it failed", state.LoopRunner)}, told: "loop_stopped runner", says: "it failed", since: 4 * minute},
		"one may be late":       {is: changes{lastSign(4*minute-1, "", state.LoopRunner)}},
		"one never gave a sign": {is: changes{heard(5 * minute), lastSign(30*day, "", state.LoopDisk)}, told: "loop_stopped disk", since: 5 * minute},
		"all but one have stopped": {
			is:   changes{lastSign(5*minute, ""), lastSign(0, "", state.LoopCount)},
			told: "loop_stopped sessions; loop_stopped disk; loop_stopped network; loop_stopped runner",
		},
		"a loop fails after a sleep": {is: changes{heard(11 * minute), lastSign(0, "why", state.LoopRunner)}, told: "loop_failing runner", since: 11 * minute},
		"it fails for the disk":      {is: changes{shut(diskLow, time.Hour), lastSign(0, "why", state.LoopDisk)}, told: diskLow},
		"who listens has stopped":    {is: changes{lastSign(5*minute, "", state.LoopSessions), setSilent(0, "no answer", time.Hour)}, told: "loop_stopped sessions"},
		"and a row says more": {
			is:   changes{heard(5 * minute), lastSign(time.Hour, "", state.LoopSessions), setFails(2, "credential_refused", 0)},
			told: "loop_stopped sessions; credential_refused " + other,
		},
		"a loop fails beside an address": {
			is:   changes{lastSign(0, "the book fails", state.LoopSessions), setFails(2, "runner_group_missing", 0)},
			told: "runner_group_missing " + other + "; loop_failing sessions",
		},
		"it stops": {is: changes{shut(stopping, time.Hour)}},
		"it ended a minute ago": {
			stopped: true, is: changes{lastSign(minute, "it fails"), setSilent(0, "503", time.Hour), startsFail(-minute),
				runnerIs(state.RunnerFinished, func(one *state.Runner) { one.FinishedAt = ago(time.Hour) })},
			told: "controller_stopped", since: minute,
		},
		"it ended as it began": {
			stopped: true, is: changes{heard(5 * time.Hour), lastSign(6*time.Hour, ""), setFails(2, "credential_refused", 6*time.Hour)},
			told: "controller_stopped", since: 5 * time.Hour,
		},
		"it was killed": {
			stopped: true, is: changes{gone, shut(diskLow, 5*time.Hour), setSilent(0, "503", 6*time.Hour),
				setFails(2, "github_failing", 5*time.Hour+minute), startsFail(0), runnerIs(state.RunnerFinished, func(*state.Runner) {})},
			told: "controller_stopped", since: 5 * time.Hour,
		},
		"what only a person ends": {
			stopped: true, is: changes{gone, setFails(2, "credential_refused", 6*time.Hour), runnerEnds(0)},
			told: "controller_stopped; credential_refused " + other + "; runner_eol " + java,
		},
		"nobody ever ran": {
			stopped: true, is: changes{func(s *Seen) { *s = Seen{At: noon, Loops: []state.Loop{{Name: state.LoopDisk}}} }},
			told: "controller_stopped", since: unsaid,
		},
		"the clock was set back":     {is: changes{heard(-2 * time.Hour), lastSign(-2*time.Hour, "")}, told: "store_failing", since: unsaid},
		"and all signs but one come": {is: changes{heard(9 * minute), lastSign(-2*time.Hour, "", state.LoopDisk), setFails(2, "github_failing", -2*time.Hour)}, told: "loop_stopped disk", since: unsaid},
		"what goes on since is told": {is: changes{heard(10 * minute), setFails(2, "github_failing", -2*time.Hour)}, told: "github_failing " + other, since: unsaid},
		"an address refuses all": {
			is: changes{unserved(strings.ToUpper(acme), "ci", "credential_refused"), setFails(0, "credential_refused", 2*time.Hour),
				setFails(1, "credential_refused", 0)},
			told: "credential_refused " + strings.ToUpper(acme), says: "(2 scale sets: small-1, large-2)", since: 2 * time.Hour,
		},
		"nor does it answer in a session": {is: changes{unserved(acme, "ci", "credential_refused"), setSilent(0, "503", 2*time.Hour)}, told: "credential_refused " + acme},
		"it lacks two groups": {
			is:   changes{unserved(acme, "ci", "runner_group_missing"), unserved(acme, "cd", "runner_group_missing")},
			told: "runner_group_missing " + acme + " (runner group ci); runner_group_missing " + acme + " (runner group cd)",
		},
		"GitHub refuses two sets": {
			is:   changes{setFails(0, "scale_set_refused", 0), setFails(1, "scale_set_refused", 0)},
			told: "scale_set_refused small-1 at " + acme + "; scale_set_refused large-2 at " + acme,
		},
		"a profile fits nowhere": {
			is:   changes{setFails(0, configInvalid, 0), setFails(2, configInvalid, 0), onSet(2, func(one *state.ScaleSet) { one.Profile = "Small" })},
			told: "config_invalid small",
		},
		"a retiring set is stuck":              {is: changes{setIs(0, state.ScaleSetRetiring), setFails(0, "scale_set_orphaned", 0)}, told: "scale_set_orphaned small-1 at " + acme},
		"a session failed in a sleep":          {is: changes{setSilent(0, "503", time.Hour), heard(10 * minute)}, told: "session_down " + acme, since: 10 * minute},
		"nobody hears it any more":             {is: changes{setIs(0, state.ScaleSetRetiring), setSilent(0, "503", time.Hour), startsFail(0), inVain(minute)}},
		"a retired one is a name":              {is: changes{setIs(0, state.ScaleSetRetired), setFails(0, "scale_set_orphaned", 0)}},
		"an idle session is beside a busy one": {is: changes{setSilent(0, "", time.Hour), setSilent(2, "", time.Hour)}},
		"beside those of another server": {
			is:   changes{setSilent(2, "", time.Hour), onSet(2, func(one *state.ScaleSet) { one.Target.Server = "github.acme.com" })},
			told: "session_down " + other,
		},
		"or of one that is retired": {
			is:   changes{setSilent(0, "", time.Hour), setSilent(1, "", time.Hour), setIs(2, state.ScaleSetRetired)},
			told: "session_down " + acme,
		},
		"it answers, and all that it says fails": {
			is: changes{setSilent(0, "the first\nthe second", 10*minute), onSet(0, func(one *state.ScaleSet) { one.LastContactAt = noon })}, told: "session_down " + acme,
			says: "the first; the second", since: 10 * minute,
		},
		"a new set is not heard yet":     {is: changes{setSilent(0, "503", time.Hour), onSet(0, func(one *state.ScaleSet) { one.StateChangedAt = ago(9 * minute) })}},
		"a silent one is refused itself": {is: changes{setSilent(2, "503", time.Hour), setFails(2, "scale_set_refused", 0)}, told: "scale_set_refused small-3 at " + other},
		"a server is silent in all": {
			is:   changes{setSilent(0, "", time.Hour), setSilent(1, "", 10*minute), setSilent(2, "", time.Hour)},
			told: "session_down " + acme + "; session_down " + other, says: "no answer comes", since: time.Hour,
		},
		"the sessions fail first":              {is: changes{setSilent(1, "503", 2*time.Hour), loud(1), setFails(0, "github_failing", time.Hour)}, told: "session_down " + strings.ToUpper(acme)},
		"the sessions fail later":              {is: changes{setSilent(0, "503", time.Hour), setFails(0, "github_failing", 2*time.Hour)}, told: "github_failing " + acme},
		"they have just begun to fail":         {is: changes{setSilent(0, "503", 5*minute), setFails(0, "github_failing", time.Hour)}, told: "github_failing " + acme},
		"it answers by its other name":         {is: changes{setFails(0, "github_failing", time.Hour), loud(1), answersFor(1, 0)}},
		"a retired set ended a session":        {is: changes{setFails(0, "github_failing", time.Hour), setIs(1, state.ScaleSetRetired), answersFor(1, 0)}, told: "github_failing " + acme},
		"another address answers":              {is: changes{setFails(0, "github_failing", time.Hour), startsFail(0), inVain(minute), answersFor(2, 0)}, told: "github_failing " + acme},
		"it answers in the sessions alone":     {is: changes{setFails(0, "github_failing", time.Hour), answersFor(1, 11*minute)}, told: "github_failing " + acme},
		"GitHub fails too since a minute ago":  {is: changes{setFails(0, "github_failing", minute), startsFail(0)}, told: "start_failing small-1 at " + acme},
		"no start is tried by a refused set":   {is: changes{startsFail(0), inVain(minute), setFails(0, "credential_refused", 0)}, told: "credential_refused " + acme},
		"nor on a full disk":                   {is: changes{startsFail(0), shut(diskLow, 0)}, told: diskLow},
		"nor on one that is not measured":      {is: changes{startsFail(0), shut(diskUnmeasured, 0)}, told: diskUnmeasured},
		"two of them failed, and no job waits": {is: changes{startsFail(0), onSet(0, func(one *state.ScaleSet) { one.ConsecutiveStartFailures = 2 })}},
		"the starts failed before":             {is: changes{startsFail(21 * minute), heard(20 * minute)}},
		"no job waits for the next runner":     {is: changes{inVain(0)}},
		"a runner in vain is of the session":   {is: changes{inVain(minute), setSilent(0, "503", time.Hour)}, told: "session_down " + acme},
		"and it has just ended":                {is: changes{inVain(minute), answersFor(0, minute)}},
		"a job has no gateway":                 {is: changes{gatewayFails(state.RunnerRegistered, alone+"it ended", 0)}, told: "gateway_failed one"},
		"a gateway may answer yet":             {is: changes{gatewayFails(state.RunnerRegistered, "no answer", 9*minute)}},
		"it does not":                          {is: changes{gatewayFails(state.RunnerRegistered, "no answer", 10*minute)}, told: "gateway_failed one"},
		"nobody needs it any more":             {is: changes{gatewayFails(state.RunnerFinished, alone+"it ended", 0)}},
		"a job takes long":                     {is: changes{runnerIs(state.RunnerRegistered, func(*state.Runner) {})}},
		"it has had its time": {
			is:   changes{runnerIs(state.RunnerRegistered, func(one *state.Runner) { one.StopDueAt = ago(10 * minute) })},
			told: runnerStuck, since: 10 * minute,
		},
		"it had, as its job completed": {
			is: changes{runnerIs(state.RunnerRegistered, func(one *state.Runner) {
				one.StopDueAt, one.AbsentFromAssignedJobsSince = ago(10*minute), ago(11*minute)
			})},
			told: runnerStuck, since: 10 * minute,
		},
		"GitHub completed it": {
			is:   changes{runnerIs(state.RunnerRegistered, func(one *state.Runner) { one.AbsentFromAssignedJobsSince = ago(time.Hour) })},
			told: runnerStuck, since: 50 * minute,
		},
		"a runner is not made": {is: changes{runnerIs(state.RunnerCreating, func(*state.Runner) {})}, told: runnerStuck, since: time.Hour},
		"it checks an image":   {is: changes{runnerIs(state.RunnerProvisioned, func(one *state.Runner) { one.ScaleSetID = 0 })}},
		"two images are refused": {
			is:   changes{imageIs("acme/java:rc", state.ImageFailed, "image_refused", 0), imageIs("acme/java:RC", state.ImageFailed, "image_refused", 0)},
			told: "image_refused acme/java:rc; image_refused acme/java:RC",
		},
		"no job works in a new one": {is: changes{imageIs(java, state.ImageCandidate, "profile_invalid", 0)}, told: "profile_invalid " + java, says: "another image of this name goes on"},
		"nor in the one in force":   {is: changes{func(s *Seen) { s.Images[0].ErrorInfo = errorOf("profile_invalid", 0) }, imageIs(java, state.ImagePrevious, "", 0)}},
		"its tag went back to one":  {is: changes{imageIs(java, state.ImagePrevious, "profile_invalid", 0)}, told: "profile_invalid " + java},
		"one leaves":                {is: changes{imageIs(java, state.ImageRetiring, "image_missing", 0)}},
		"a registry fails": {
			is: changes{imageIs(java, state.ImageCurrent, "registry_failing", time.Hour), imageIs(java, state.ImageCandidate, "registry_failing", 0),
				imageIs(java, state.ImageCandidate, "registry_failing", 11*minute), imageIs(toolsImage, state.ImageCandidate, "registry_failing", 0)},
			told: "registry_failing ghcr.io", says: "(the image " + java + ")",
		},
		"six images wait for the disk":  {is: changes{shut(diskLow, 0), waitForDisk(6)}, told: diskLow},
		"one has filled its disk again": {is: changes{imageIs(java, state.ImageCandidate, "disk_low", 10*minute)}, told: "disk_low " + java},
		"it has just done so":           {is: changes{imageIs(java, state.ImageCandidate, "disk_low", 9*minute)}},
		"what was wrong before a sleep": {
			is: changes{heard(9 * minute), imageIs("new", state.ImageFailed, "image_refused", time.Hour), imageIs("newer", state.ImageCandidate, "image_unchecked", time.Hour),
				imageIs("newest", state.ImageCandidate, "", time.Hour), inVain(minute), setSilent(1, "503", time.Hour), setFails(2, "github_failing", time.Hour),
				gatewayFails(state.RunnerRegistered, "why", time.Hour), runnerIs(state.RunnerFinished, func(one *state.Runner) { one.FinishedAt = ago(time.Hour) }),
				lastSign(0, "why", state.LoopDisk)},
		},
		"it does not come":             {is: changes{imageIs("new", state.ImageCandidate, "", 30*minute)}, told: "image_pending new"},
		"nor while the engine is away": {is: changes{imageIs("new", state.ImageCandidate, "", time.Hour), shut(networksUnread, 0)}, told: networksUnread},
		"another serves meanwhile": {
			is: changes{imageIs(java, state.ImageCandidate, "", time.Hour), imageIs("new", state.ImagePrevious, "", 0), imageIs("new", state.ImageCandidate, "", time.Hour)},
		},
		"a runner ends in a week":     {is: changes{runnerEnds(week)}, told: "runner_eol_soon " + java, says: "as Runpool reckons"},
		"it was the one before":       {is: changes{runnerEnds(0), func(s *Seen) { s.Images[0].State = state.ImagePrevious }}},
		"the next one does not serve": {is: changes{runnerEnds(week), imageIs(java, state.ImageCandidate, "image_missing", 10*minute)}, told: "runner_eol_soon " + java + "; image_missing " + java},
		"none that comes lasts longer": {
			is: changes{runnerEnds(week), imageIs(toolsImage, state.ImageCandidate, "", 0), imageIs(java, state.ImagePrevious, "", 0), nextHas("2.339.0"),
				func(s *Seen) { s.Images[len(s.Images)-1].RunnerEOLAt = ago(-day) }},
			told: "runner_eol_soon " + java,
		},
		"it ends later":            {is: changes{runnerEnds(week + 1)}},
		"the next one comes":       {is: changes{runnerEnds(week), nextHas("2.341.0")}},
		"the next one is no newer": {is: changes{runnerEnds(week), nextHas("2.340.0")}, told: "runner_eol_soon " + java},
		"the next one comes late":  {is: changes{runnerEnds(0), nextHas("")}, told: "runner_eol " + java},
	})
}

// TestAStateThatCannotBeReadIsAnError, and never a machine that needs nobody.
func TestAStateThatCannotBeReadIsAnError(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		look := func() error {
			return s.store.View(s.Context(), func(v *state.View) error { _, err := See(v); return err })
		}
		before := s.store.Calls(statetest.Statements)
		s.must(look())
		for skip := range s.store.Calls(statetest.Statements) - before {
			s.store.Break(statetest.Statements, statetest.Times(1, errors.New("the disk is broken")).After(skip))
			if look() == nil {
				s.Errorf("after %d statements a broken disk is no error", skip)
			}
		}
	})
}
