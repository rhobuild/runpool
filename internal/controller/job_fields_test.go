// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// given is what comes of a profile: the set as the pool has it, the runner by which the reach is
// asked for, and the job.
type given struct {
	served runners.Served
	runner runners.Runner
	job    capsule.Job
}

// gives has a runner of the one profile of a configuration start as the pool starts one. A file has
// its name in it, and one that is called run may be run.
func (s *stand) gives(f config.File) (got given) {
	s.Helper()
	p, files := f.Profiles[0], config.Files{}
	for _, f := range p.Files {
		files.Contents = append(files.Contents, config.Content{Path: f.Path, Data: secret.Hide(f.Name), Execute: f.Name == "run"})
	}
	s.files = map[string]config.Files{p.Name: files}
	j := s.jobs(p)
	j.Isolation = f.Isolation
	j.Reach = func(r runners.Runner) (engine.Network, egress.Reach, error) {
		got.runner = r
		return s.job.Uplink, s.job.Reach, nil
	}
	of := servings{profiles: map[string]config.Profile{labels.Fold(p.Name): p}}
	got.served = of.served(1, p.Name, false)
	job, err := j.For(s.Context(), runners.Runner{ID: 1, ScaleSetID: 1, Profile: got.served.Profile, Size: got.served.Size})
	s.must(err)
	got.job = job
	return got
}

// TestEachFieldOfTheConfigurationReachesItsJob, one by one, so that none is read and does nothing. Those
// that are of no job alone are in TestEachFieldChangesWhatServeDoes.
func TestEachFieldOfTheConfigurationReachesItsJob(t *testing.T) {
	t.Parallel()
	type field struct {
		change func(f *config.File, p *config.Profile)
		is     func(g given) bool
	}
	hidden := func(got []secret.Text, want ...string) bool {
		return slices.EqualFunc(got, want, func(one secret.Text, text string) bool { return one.Equal(secret.Hide(text)) })
	}
	fields := map[string]field{
		"File.Isolation": {func(f *config.File, _ *config.Profile) { f.Isolation = "another" }, func(g given) bool { return g.job.Wall == "another" }},
		"Profile.Name": {func(_ *config.File, p *config.Profile) { p.Name = "java" },
			func(g given) bool { return g.served.Profile == "java" && g.runner.Profile == "java" }},
		"Profile.CPU":        {func(_ *config.File, p *config.Profile) { p.CPU = 3e9 }, func(g given) bool { return g.job.Limits.Processors == 3e9 }},
		"Profile.Memory":     {func(_ *config.File, p *config.Profile) { p.Memory = 5 << 30 }, func(g given) bool { return g.job.Limits.Memory == 5<<30 }},
		"Profile.Swap":       {func(_ *config.File, p *config.Profile) { p.Swap = 1 << 30 }, func(g given) bool { return g.job.Limits.Swap == 1<<30 }},
		"Profile.PIDs":       {func(_ *config.File, p *config.Profile) { p.PIDs = 2048 }, func(g given) bool { return g.job.Limits.Processes == 2048 }},
		"Profile.JobTimeout": {func(_ *config.File, p *config.Profile) { p.JobTimeout = time.Hour }, func(g given) bool { return g.served.Lasts == time.Hour }},
		"Shared.Env": {func(_ *config.File, p *config.Profile) {
			p.Env = []config.Variable{{Name: "A", Value: "1=2"}, {Name: "B"}}
		},
			func(g given) bool { return hidden(g.job.Variables, "A=1=2", "B=") }},
		"Shared.Files": {func(_ *config.File, p *config.Profile) {
			p.Files = []config.Placed{{Path: "/etc/one", Name: "one"}, {Path: "/bin/run", Name: "run"}}
		},
			func(g given) bool {
				f := g.job.Files
				return len(f) == 2 && f[0].Path == "/etc/one" && !f[0].Execute && f[1].Path == "/bin/run" && f[1].Execute &&
					hidden([]secret.Text{f[0].Content, f[1].Content}, "one", "run")
			}},
	}
	file := func() config.File {
		return config.File{Isolation: config.None, Profiles: []config.Profile{whole("linux")}}
	}
	play(t, nil, func(s *stand) {
		for name, one := range fields {
			changed := file()
			one.change(&changed, &changed.Profiles[0])
			if before, after := s.gives(file()), s.gives(changed); one.is(before) || !one.is(after) {
				s.Errorf("the field %s reaches nothing: %+v is given before it changes, and %+v after", name, before, after)
			}
		}
	})
}
