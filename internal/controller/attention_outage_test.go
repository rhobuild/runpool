// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/disk"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/isolation"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// breaking prepares the parts of a program for an outage, before it runs. What it gives begins the
// outage, and what that gives mends it.
type breaking func(s *stand, p *Parts) (begin func() (mend func()))

func ofGitHub(route simulator.Route, fault simulator.Fault) breaking {
	return func(s *stand, _ *Parts) func() func() { return func() func() { return s.github.Break(route, fault) } }
}

func ofEngine(call enginetest.Call, fault enginetest.Fault) breaking {
	return func(s *stand, _ *Parts) func() func() { return func() func() { return s.engine.Break(call, fault) } }
}

// stays is of what is wrong from the start, and which nobody mends.
func stays(wrong func(p *Parts)) breaking {
	return func(_ *stand, p *Parts) func() func() {
		wrong(p)
		return func() func() { return func() {} }
	}
}

// answersOf has a part of the program, which answers well, answer something else for a while.
func answersOf[T any](part func(p *Parts) *func(context.Context) (T, error), wrong T, err error) breaking {
	return func(_ *stand, p *Parts) func() func() {
		at, broken := part(p), new(atomic.Bool)
		sound := *at
		*at = func(ctx context.Context) (T, error) {
			if broken.Load() {
				return wrong, err
			}
			return sound(ctx)
		}
		return func() func() { broken.Store(true); return func() { broken.Store(false) } }
	}
}

// misses serves an organization in a runner group that it does not have yet.
func misses(s *stand, p *Parts) func() func() {
	p.File.Targets = []config.Target{{URLs: []address.Address{{Scope: address.Organization, Host: "github.com", Owner: "acme", URL: "https://github.com/acme"}},
		RunnerGroup: "builders", Credential: "token", Profiles: []string{"linux"}}}
	return func() func() { return func() { s.github.Group("acme", simulator.RunnerGroup{Name: "builders"}) } }
}

// sleeps is a machine on which nothing goes on for an hour, just after GitHub began to fail. It answers
// again by the end, and nobody looks meanwhile.
func sleeps(s *stand, _ *Parts) func() func() {
	return func() func() {
		mends := s.github.Break(simulator.Everything, simulator.Always(http.StatusServiceUnavailable))
		s.pass(5 * time.Minute)
		wakes := s.store.Break(statetest.Writes, statetest.Always(errors.New("the machine sleeps")))
		s.pass(time.Hour)
		mends()
		wakes()
		s.pass(10 * time.Second)
		return func() {}
	}
}

// leaks has the check of a machine see a job leave it, for as long as one does.
func leaks(p *Parts, does func() bool) {
	p.Check = func(context.Context, capsule.Maker, isolation.Asked) (v isolation.Verdict, err error) {
		if does() {
			v.Failures = []isolation.Failure{{Property: isolation.HostHearsNoJob, Text: "a job reached 192.168.1.7:22"}}
		}
		return v, nil
	}
}

// atRestart is an outage that begins as one program ends, and is there as the next one starts. That one
// has its images.
func atRestart(is breaking) breaking {
	return func(s *stand, p *Parts) func() func() {
		begin := is(s, p)
		return func() func() {
			before := s.run(*p)
			s.pass(time.Minute)
			mend := begin()
			before.dies()
			return mend
		}
	}
}

// spoilt is a profile of which a variable keeps the jobs from working by now, as an update may have it.
func spoilt(s *stand, p *Parts) func() func() {
	spoils := new(atomic.Bool)
	p.File.Profiles[0].Env = mistake
	s.tries = func(o protocol.Order) (w protocol.Word) {
		if spoils.Load() {
			w = mistaken(o)
		}
		return w
	}
	return func() func() { spoils.Store(true); return func() { spoils.Store(false) } }
}

// crowded is a machine whose room is all of one job, for an hour.
func crowded(s *stand, p *Parts) func() func() {
	s.guided()
	p.File.Profiles[0].CPU = 7e9
	*p = s.parts(p.File)
	return func() func() { s.runs(time.Hour, "linux"); s.pass(10 * time.Second); return func() {} }
}

// unseen has the check of the machine fail too for as long as something is out of order, and say why.
func unseen(why string, by ...breaking) breaking {
	return func(s *stand, p *Parts) func() func() {
		var broken atomic.Bool
		p.Check = func(context.Context, capsule.Maker, isolation.Asked) (v isolation.Verdict, err error) {
			if broken.Load() {
				err = errors.New(why)
			}
			return v, err
		}
		return func() func() {
			broken.Store(true)
			mends := []func(){func() { broken.Store(false) }}
			for _, one := range by {
				mends = append(mends, one(s, p)())
			}
			return func() {
				for _, mend := range mends {
					mend()
				}
			}
		}
	}
}

func disksOf(p *Parts) *func(context.Context) ([]disk.Space, error)        { return &p.Disks }
func networksOf(p *Parts) *func(context.Context) (hostnet.Networks, error) { return &p.Networks }

// TestAnOutageHasOneName, whichever parts of the whole program find it, from when a person has to know
// of it until it is mended. He is told neither too soon, of what goes by itself, nor of anything else.
func TestAnOutageHasOneName(t *testing.T) {
	t.Parallel()
	const minute, rest = time.Minute, 15 * time.Minute
	const never = -rest // nobody mends it, so nothing is watched after
	low := []disk.Space{space(10*gib, root, inDir)}
	for name, c := range map[string]struct {
		first bool // it is there as the program starts, and does not come once all went well
		is    breaking
		told  string // the beginning of each name, in their order
		why   string // in the text of the first
		after time.Duration
		over  time.Duration // at most, once it is mended
	}{
		"GitHub fails as it starts":  {true, ofGitHub(simulator.Everything, simulator.Always(503)), "github_failing " + acme, "503", 10 * minute, 9 * minute},
		"GitHub fails":               {false, ofGitHub(simulator.Everything, simulator.Always(503)), "session_down " + acme, "503", 10 * minute, 2 * minute},
		"GitHub does not answer":     {false, ofGitHub(simulator.Everything, simulator.Never()), "session_down " + acme, "no answer came", 10 * minute, 2 * minute},
		"GitHub asks to wait":        {false, ofGitHub(simulator.Everything, simulator.Limited(1000, time.Hour)), "session_down " + acme, "asks to wait", 10 * minute, 35 * minute},
		"it asks one runner to wait": {false, ofGitHub(simulator.JIT, simulator.Limited(1000, time.Hour)), "github_failing " + acme, "asked to wait", 10 * minute, 35 * minute},
		"another has the session":    {false, ofGitHub(simulator.Poll, simulator.Always(409)), "session_down " + acme, "409", 10 * minute, 2 * minute},
		"the credential is refused":  {false, ofGitHub(simulator.Everything, simulator.Always(401)), "credential_refused " + acme, "401", 0, 10 * minute},
		"there is no runner group":   {true, misses, "runner_group_missing https://github.com/acme (runner group builders)", "", 0, 10 * minute},
		// In these two a runner takes a second to be ready, so all three begin before the first fails. The
		// next one waits for as long as so many failures ask, and how many began would be chance.
		"no runner gets a job": {false, func(s *stand, p *Parts) func() func() {
			s.slow = time.Second
			return ofGitHub(simulator.JIT, simulator.Always(500))(s, p)
		}, "runner_failing linux.x64.", "500", 15 * minute, 3 * minute},
		"each runner ends by itself": {false, func(s *stand, _ *Parts) func() func() {
			s.slow = time.Second
			return func() func() { s.broken = true; return func() { s.broken = false } }
		}, "runner_failing linux.x64.", "its code is", 15 * minute, 10 * minute},
		"no runner can be made": {false, ofEngine(enginetest.Create, enginetest.Always(errors.New("no space"))), "start_failing linux.x64.", "", 4 * minute, 10 * minute},
		"nor to check an image": {true, ofEngine(enginetest.Create, enginetest.Always(errors.New("no space"))), "image_unchecked " + java, "no space", 10 * minute, 50 * minute},
		"nor to check it again": {true, atRestart(unseen("no space", ofEngine(enginetest.Create, enginetest.Always(errors.New("no space"))))),
			"isolation_unchecked", "no space", 10 * minute, 10 * minute},
		"what it has is not known":   {false, ofEngine(enginetest.Owned, enginetest.Always(errors.New("500"))), "runner_stuck", "", 10 * minute, 2 * minute},
		"it shows no image":          {false, ofEngine(enginetest.Image, enginetest.Always(errors.New("500"))), "start_failing linux.x64.", "", 4 * minute, 10 * minute},
		"the registry gives none":    {true, ofEngine(enginetest.Pull, enginetest.Always(errors.New("503"))), "image_missing " + java, "503", 10 * minute, 50 * minute},
		"no runner can be removed":   {false, ofEngine(enginetest.Remove, enginetest.Always(errors.New("busy"))), "runner_stuck", "", 10 * minute, minute},
		"the registry fails":         {true, ofEngine(enginetest.Digest, enginetest.Always(errors.New("503"))), "loop_failing runner", "ghcr.io", 11 * minute, 50 * minute},
		"Docker is away":             {false, func(s *stand, _ *Parts) func() func() { return func() func() { return s.engine.Down(true) } }, "networks_unread, controller_stopped", "", 0, 5 * minute},
		"Docker does not answer":     {false, ofEngine(enginetest.Everything, enginetest.Never()), "networks_unread, controller_stopped", "", 0, 5 * minute},
		"Docker refuses all":         {false, ofEngine(enginetest.Everything, enginetest.Always(errors.New("500"))), "networks_unread", "500", 0, minute},
		"the networks are not read":  {false, answersOf(networksOf, hostnet.Networks{}, errors.New("no netlink")), "networks_unread", "no netlink", 0, minute},
		"the disk is low":            {false, answersOf(disksOf, low, nil), "disk_low", "10GiB", 0, 2 * minute},
		"it is as it starts":         {true, answersOf(disksOf, low, nil), "disk_low", "(the image " + java + ")", 0, 2 * minute},
		"the disks are not measured": {true, answersOf(disksOf, nil, errors.New("no such disk")), "disk_unmeasured", "no such disk (the image " + java + ")", 0, 2 * minute},
		"a job is not kept in": {true, func(s *stand, p *Parts) func() func() {
			broken := new(atomic.Bool)
			leaks(p, broken.Load)
			return func() func() { broken.Store(true); return func() { broken.Store(false) } }
		}, "isolation_failed", "reached", 0, 10 * minute},
		"nothing outside answers": {true, atRestart(unseen("nothing answers", ofGitHub(simulator.Everything, simulator.Never()),
			ofEngine(enginetest.Digest, enginetest.Always(errors.New("no route"))))), "isolation_unchecked", "github.com:443: nothing answers", 10 * minute, 10 * minute},
		"a job has all the room": {true, atRestart(crowded), "", "", 0, 0},
		"a profile never fits":   {true, stays(func(p *Parts) { p.File.Reserve.CPU = 7e9 }), "config_invalid linux", "", 0, never},
		"it spoils its jobs":     {true, atRestart(spoilt), "config_invalid linux", "without its env and its files", 0, 50 * minute},
		"it lacks a file":        {true, stays(func(p *Parts) { p.Files[0].Err = errors.New("no such file") }), "config_invalid linux", "no such file", 0, never},
		"the state takes nothing": {false, func(s *stand, _ *Parts) func() func() {
			return func() func() { return s.store.Break(statetest.Writes, statetest.Always(errors.New("full"))) }
		}, "store_failing", "", 3 * minute, minute},
		"the machine sleeps": {false, sleeps, "", "", 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			play(t, nil, func(s *stand) {
				parts := s.parts(s.asked())
				begin := c.is(s, &parts)
				mend, p := func() {}, (*program)(nil)
				if c.first {
					mend = begin()
				}
				if p = s.run(parts); !c.first {
					s.watches(p, 12*time.Minute, func(told []Attention) bool { return len(told) == 0 })
					mend = begin()
				}
				began, names := time.Now(), []string(nil)
				for range 3 {
					s.runs(10*time.Second, "linux")
				}
				s.watches(p, 30*time.Minute, func(told []Attention) bool {
					since := time.Since(began)
					if len(told) != 1 {
						return len(told) == 0 && (c.told == "" || since <= c.after+2*time.Minute)
					}
					if names == nil && (since < c.after || told[0].Since.Sub(began).Abs() > 2*time.Minute || !strings.Contains(told[0].Message, c.why)) {
						return false
					}
					names = append(names, strings.TrimSpace(told[0].Code+" "+told[0].About))
					return true
				})
				names = slices.Compact(names)
				if want := strings.Split(c.told, ", "); c.told != "" && !slices.EqualFunc(names, want, strings.HasPrefix) {
					s.Fatalf("it is told by the names %q; want %q", names, want)
				}
				mend()
				if p.over() {
					p.dies()
					p = s.run(parts)
				}
				mended := time.Now()
				s.watches(p, c.over+rest, func(told []Attention) bool {
					return len(told) == 0 || time.Since(mended) <= c.over && len(told) == 1 && strings.HasPrefix(told[0].Code, strings.Fields(names[len(names)-1])[0])
				})
				p.dies()
			})
		})
	}
}

// watches looks each half minute at what needs a person, as whoever watches a machine does.
func (s *stand) watches(p *program, long time.Duration, right func(told []Attention) bool) {
	s.Helper()
	for began := time.Now(); time.Since(began) < long; {
		s.pass(30 * time.Second)
		if told := s.needs(!p.over()); !right(told) {
			s.Errorf("after %s it tells %+v", time.Since(began), told)
			return
		}
	}
}

// needs is what the state says that needs a person.
func (s *stand) needs(running bool) []Attention {
	s.Helper()
	var seen Seen
	s.must(s.store.View(s.Context(), func(v *state.View) (err error) { seen, err = See(v); return err }))
	return seen.Attention(running)
}

// over says whether the program ended by itself. The state is open then for whoever looks.
func (p *program) over() bool {
	if len(p.ended) > 0 && !p.gone {
		p.gone, p.s.store = true, p.s.store.Restart()
	}
	return p.gone
}

// TestAControllerThatGetsNowhereIsTold: something ends it in each start, before it can say whether the
// machine takes jobs, and starts it again. What the last one said of that is no answer, and that the machine
// did not keep a job in is what is told, once this many starts did not see it mended.
func TestAControllerThatGetsNowhereIsTold(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		before bool // one served before the first of them
		loops  bool // each gets as far as its loops, and the check of what keeps the jobs in hangs
		ends   func(p *program)
		told   string
	}{
		"the first one":              {false, false, (*program).dies, starting},
		"one that was kept":          {true, false, (*program).dies, starting},
		"one that is stopped":        {true, true, func(p *program) { p.leaves() }, starting},
		"one that found a job leave": {true, true, (*program).dies, isolationFailed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			play(t, nil, func(s *stand) {
				f := s.asked()
				if c.before {
					parts, found := s.parts(f), []string(nil)
					if c.told == isolationFailed {
						leaks(&parts, func() bool { return true })
						found = []string{isolationFailed}
					}
					p := s.run(parts)
					s.watches(p, 20*time.Minute, func(told []Attention) bool { return slices.Equal(brief(told), found) })
					c.ends(p)
				}
				if !c.loops {
					s.engine.Break(enginetest.Facts, enginetest.Never())
				}
				for began := time.Now(); time.Since(began) < 20*time.Minute; {
					parts := s.parts(f)
					if c.loops {
						parts.Check = func(ctx context.Context, _ capsule.Maker, _ isolation.Asked) (v isolation.Verdict, err error) {
							<-ctx.Done()
							return v, ctx.Err()
						}
					}
					p := s.run(parts)
					s.pass(50 * time.Second)
					c.ends(p)
					since, told := time.Since(began), strings.Join(brief(s.needs(true)), "; ")
					if told != c.told && since > patience+time.Minute || told != "" && since < patience {
						s.Errorf("%s after the first start it tells %q", since, told)
					}
					if told := brief(s.needs(false)); !slices.Equal(told, []string{controllerStopped}) {
						s.Errorf("with no controller it tells %q", told)
					}
					s.pass(10 * time.Second)
				}
			})
		})
	}
}

// TestARestartIsNoAlarm: what the last controller found wrong is over when the next one starts. What is
// not is told again, once that one has seen it.
func TestARestartIsNoAlarm(t *testing.T) {
	t.Parallel()
	for _, off := range []time.Duration{10 * time.Second, 72 * time.Hour} {
		for _, goesOn := range []bool{false, true} {
			play(t, nil, func(s *stand) {
				f := s.asked()
				p := s.run(s.parts(f))
				s.pass(5 * time.Minute)
				mends := []func(){
					s.github.Break(simulator.Everything, simulator.Always(http.StatusUnauthorized)),
					s.engine.Break(enginetest.Create, enginetest.Always(errors.New("no space"))),
					s.engine.Break(enginetest.Remove, enginetest.Always(errors.New("busy"))),
				}
				for range 3 {
					s.runs(10*time.Second, "linux")
				}
				s.pass(20 * time.Minute)
				if told := s.needs(true); len(told) < 2 {
					s.Fatalf("while all goes wrong it tells %+v", told)
				}
				p.dies()
				s.pass(off)
				for i, mend := range mends {
					if i > 0 || !goesOn {
						mend()
					}
				}
				p = s.run(s.parts(f))
				began := time.Now()
				s.watches(p, 25*time.Minute, func(told []Attention) bool {
					if goesOn && (len(told) > 0 || time.Since(began) > 5*time.Minute) {
						return slices.Equal(brief(told), []string{"credential_refused " + acme})
					}
					return len(told) == 0
				})
				p.dies()
			})
		}
	}
}
