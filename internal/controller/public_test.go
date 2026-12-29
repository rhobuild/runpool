// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
)

// ofGroup has the one entry of a configuration serve an organization or an enterprise in a runner group.
func ofGroup(f *config.File, url string) {
	at, err := address.Parse(url)
	if err != nil {
		panic(err)
	}
	f.Targets[0].URLs, f.Targets[0].RunnerGroup = []address.Address{at}, "builders"
}

// refused fails the test unless one thing needs a person: that anybody could send jobs to an address. The
// state says it in one place.
func (s *stand) refused(about string) {
	s.Helper()
	if told := s.needs(true); len(told) != 1 || told[0].Code != scalesets.PublicRepository || told[0].About != about || told[0].Since.IsZero() {
		s.Errorf("it tells %+v; want that %s is public. The log says\n%s", told, about, s.logged())
	}
	rows := slices.ContainsFunc(s.sets(), func(r scalesets.Row) bool { return r.ErrorInfo.Code == scalesets.PublicRepository })
	if unserved := s.host().UnservedTargets; rows == (len(unserved) > 0) {
		s.Errorf("the state has the sets %+v and the targets with none %+v", s.sets(), unserved)
	}
}

// TestNoJobOfAStrangerBegins, wherever anybody may send one and no entry accepts that, from the first second
// of a controller. Once GitHub says that nobody may, its jobs are taken within an hour.
func TestNoJobOfAStrangerBegins(t *testing.T) {
	t.Parallel()
	const own, group = "https://github.com/" + repository, " (runner group builders)"
	opens := func(at string) func(s *stand, public bool) {
		return func(s *stand, public bool) {
			s.github.Group(at, simulator.RunnerGroup{Name: "builders", Public: public})
		}
	}
	publishes := func(s *stand, public bool) { s.github.Publish(repository, public) }
	for name, tc := range map[string]struct {
		change func(f *config.File)
		public func(s *stand, public bool)
		// was says what of the time of a controller before this one, which had an hour for each, and accepted
		// whether its entry accepted public repositories. With nothing there was none.
		was      []bool
		accepted bool
		silent   bool // GitHub does not answer to this one at first
		about    string
	}{
		"a public repository":     {public: publishes, about: own},
		"an organization's group": {change: func(f *config.File) { ofGroup(f, "https://github.com/acme") }, public: opens("acme"), about: "https://github.com/acme" + group},
		"an enterprise's group": {change: func(f *config.File) { ofGroup(f, "https://github.com/enterprises/umbrella") }, public: opens("enterprises/umbrella"),
			about: "https://github.com/enterprises/umbrella" + group},
		"it became public while none ran":                    {public: publishes, was: []bool{false}, about: own},
		"it was refused, and GitHub does not answer":         {public: publishes, was: []bool{false, true}, silent: true, about: own},
		"it is accepted no more, and GitHub does not answer": {public: publishes, was: []bool{true}, accepted: true, silent: true, about: own},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			play(t, nil, func(s *stand) {
				f, mend := s.asked(), func() {}
				if tc.change != nil {
					tc.change(f)
				}
				parts := s.parts(f)
				if len(tc.was) > 0 {
					f.Targets[0].UnsafePublicRepositories = tc.accepted
					tc.public(s, tc.was[0])
					one := s.run(parts)
					for _, public := range tc.was {
						tc.public(s, public)
						s.pass(time.Hour + 5*time.Minute)
					}
					one.leaves()
					f.Targets[0].UnsafePublicRepositories = false
				}
				tc.public(s, true)
				run := s.runs(time.Minute, "linux")
				if tc.silent {
					mend = s.github.Break(simulator.Address, simulator.Always(http.StatusServiceUnavailable))
				}
				p := s.run(parts)
				s.pass(20 * time.Minute)
				if job := s.github.Job(run); !job.Started.IsZero() || s.calls(simulator.JIT) > 0 {
					s.Errorf("the job of a stranger is %+v, and %d runners were made", job, s.calls(simulator.JIT))
				}
				s.refused(tc.about)
				mend()
				tc.public(s, false)
				s.pass(time.Hour + 5*time.Minute)
				if told := s.needs(true); !s.succeeded(run) || len(told) > 0 {
					s.Errorf("once nobody else may send one its job is %+v, and it tells %+v", s.github.Job(run), told)
				}
				p.leaves()
				s.quiet(simulator.JobUnserved) // GitHub goes on by the last number of the controller before.
			})
		})
	}
}

// TestARepositoryThatBecomesPublicCutsNoJob: the one that runs goes on to its end, and none begins after it.
// The same scale set goes on once the repository is private again, with the job that waited.
func TestARepositoryThatBecomesPublicCutsNoJob(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		p := s.run(s.parts(s.asked()))
		first := s.runs(3*time.Hour, "linux")
		s.pass(10 * time.Minute)
		s.github.Publish(repository, true)
		s.pass(time.Hour)
		// Long enough not to end as the token of the queue does: that cuts the renewal, and the next poll comes at once.
		next := s.runs(5*time.Minute, "linux")
		s.pass(3 * time.Hour)
		if job := s.github.Job(next); !s.succeeded(first) || !job.Assigned.IsZero() {
			s.Errorf("the job that ran is %+v, and the next one %+v", s.github.Job(first), job)
		}
		s.refused("https://github.com/" + repository)
		s.github.Publish(repository, false)
		s.pass(time.Hour + 5*time.Minute)
		if !s.succeeded(next) || s.calls(simulator.Create) != 1 || s.calls(simulator.Delete) != 0 {
			s.Errorf("the job that waited is %+v, by %d scale sets", s.github.Job(next), s.calls(simulator.Create))
		}
		p.leaves()
		s.quiet()
	})
}

// TestWhatServesGoesOnWhileGitHubDoesNotSayWhoMaySendJobs: over the hour at which it is asked again, and over
// a restart. So does what is public and accepted by its entry.
func TestWhatServesGoesOnWhileGitHubDoesNotSayWhoMaySendJobs(t *testing.T) {
	t.Parallel()
	for name, fault := range map[string]simulator.Fault{
		"it fails": simulator.Always(http.StatusServiceUnavailable), "it gives no answer": simulator.Never(),
		"it refuses": simulator.Always(http.StatusForbidden),
	} {
		for of, change := range map[string]func(s *stand, f *config.File){
			"a private repository": func(*stand, *config.File) {},
			"a public repository":  func(s *stand, _ *config.File) { s.github.Publish(repository, true) },
			"a public group": func(s *stand, f *config.File) {
				ofGroup(f, "https://github.com/acme")
				s.github.Group("acme", simulator.RunnerGroup{Name: "Builders", Public: true})
			},
		} {
			t.Run(name+", "+of, func(t *testing.T) {
				t.Parallel()
				play(t, nil, func(s *stand) {
					f := s.asked()
					f.Targets[0].UnsafePublicRepositories = of != "a private repository"
					change(s, f)
					parts := s.parts(f)
					p := s.run(parts)
					s.pass(5 * time.Minute)
					s.github.Break(simulator.Address, fault)
					for _, dies := range []bool{false, true} {
						if s.pass(2 * time.Hour); dies {
							p.dies()
							p = s.run(parts)
						}
						run := s.runs(time.Minute, "linux")
						if s.pass(5 * time.Minute); !s.succeeded(run) {
							s.Errorf("after a restart: %t, its job is %+v. The log says\n%s", dies, s.github.Job(run), s.logged())
						}
					}
					p.dies()
				})
			})
		}
	}
}
