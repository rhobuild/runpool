// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"reflect"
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

// TestEachFieldOfTheConfigurationReachesItsJob, one by one, so that none is read and does nothing. A
// field that nobody says here anything of is an error.
func TestEachFieldOfTheConfigurationReachesItsJob(t *testing.T) {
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
	// others are of no job, or reach it by somebody else than who makes it.
	const (
		apart  = "each field of it is here by itself"
		sets   = "it is of the scale sets at GitHub"
		itself = "it is of the controller itself"
	)
	others := map[string]string{
		"File.Reserve":      "it is what no job gets",
		"File.EveryProfile": "each profile has it inside",
		"File.Profiles":     apart, "File.Targets": apart, "Profile.Shared": apart,
		"File.Credentials":  "no job has one",
		"File.CacheVolumes": "it says when one that no job has is removed",
		"File.History":      itself, "File.Log": itself, "File.Warnings": itself,
		"File.Network":             "whoever is asked for the reach has it",
		"Profile.Where":            "it is for whoever tells what is wrong with the profile",
		"Profile.Image":            "the row of a runner has it by its digest",
		"Profile.ImageCredential":  "it opens the registry of the image",
		"Shared.Labels":            sets,
		"Shared.AllowPrivateCIDRs": "whoever is asked for the reach has them, by the name of the profile",
		"Target.URLs":              sets, "Target.RunnerGroup": sets, "Target.Credential": sets, "Target.Profiles": sets, "Target.UnsafePublicRepositories": sets,
		"Target.CacheVolume": "it comes with the row of the scale set, when that one is served",
	}
	file := func() config.File {
		return config.File{Isolation: config.None, Profiles: []config.Profile{whole("linux")}}
	}
	play(t, nil, func(s *stand) {
		for _, of := range []reflect.Type{reflect.TypeFor[config.File](), reflect.TypeFor[config.Profile](), reflect.TypeFor[config.Shared](), reflect.TypeFor[config.Target]()} {
			for i := range of.NumField() {
				name := of.Name() + "." + of.Field(i).Name
				one, is := fields[name]
				if !is {
					if others[name] == "" {
						s.Errorf("nothing says where the field %s of the configuration goes", name)
					}
					continue
				}
				changed := file()
				one.change(&changed, &changed.Profiles[0])
				if before, after := s.gives(file()), s.gives(changed); one.is(before) || !one.is(after) {
					s.Errorf("the field %s reaches nothing: %+v is given before it changes, and %+v after", name, before, after)
				}
			}
		}
	})
}
