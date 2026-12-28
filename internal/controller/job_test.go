// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// whole is a profile whose runners have the room of a capsule, in the place of the ones that sized
// gives.
func whole(name string, words ...string) config.Profile {
	return config.Profile{Name: name, Shared: config.Shared{Labels: words}, CPU: 2e9, Memory: 4 << 30, PIDs: 1024, JobTimeout: 8 * time.Hour}
}

// TestEachProfileGivesItsOwn: what one of them hides never comes to a job of another.
func TestEachProfileGivesItsOwn(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		var all []config.Profile
		s.files = map[string]config.Files{}
		for i, name := range []string{"linux", "java", "go"} {
			p := whole(name)
			p.PIDs, p.Env = int64(1000+i), []config.Variable{{Name: "TOKEN", Value: name}}
			s.files[name] = config.Files{Contents: []config.Content{{Path: "/etc/" + name, Data: secret.Hide(name)}}}
			all = append(all, p)
		}
		j := s.jobs(all...)
		for i, p := range all {
			job, err := j.For(s.Context(), runners.Runner{ID: 1, Profile: p.Name})
			s.must(err)
			if len(job.Variables) != 1 || !job.Variables[0].Equal(secret.Hide("TOKEN="+p.Name)) ||
				len(job.Files) != 1 || job.Files[0].Path != "/etc/"+p.Name || !job.Files[0].Content.Equal(secret.Hide(p.Name)) || job.Limits.Processes != int64(1000+i) {
				s.Errorf("a job of %s is made for %+v", p.Name, job)
			}
		}
	})
}

// TestTheJobsOfAnInstanceAreOneGroup for the kernel, whatever their profiles are, and those of
// another instance of the machine are another. What each one says takes little of the disk of all.
func TestTheJobsOfAnInstanceAreOneGroup(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		group := func(instance string, r runners.Runner) string {
			j := s.jobs(whole("linux"), whole("java"))
			j.Instance = instance
			job, err := j.For(s.Context(), r)
			s.must(err)
			if most := int64(64 << 20); job.Limits.Log > most {
				s.Errorf("the engine keeps %d bytes of what a job says; with more than %d the jobs of a day fill a disk", job.Limits.Log, most)
			}
			return job.Limits.Parent
		}
		first, second := runners.Runner{ID: 1, Name: "runner-1", Profile: "linux"}, runners.Runner{ID: 2, Name: "runner-2", Profile: "java"}
		one, beside, other := group("one", first), group("one", second), group("two", first)
		if one != beside || one == other {
			s.Errorf("two jobs are in the groups %q and %q, and one of another instance in %q", one, beside, other)
		}
	})
}

// TestTheImageIsThatOfTheRow, though another one came into force since the runner was written down,
// and so is its size. The profile may be there in other capitals than the configuration has.
func TestTheImageIsThatOfTheRow(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		first := runners.Image{Reference: "java", Digest: "1", RunnerVersion: "2.339.1"}
		s.force("2")
		j := s.jobs(whole("Java"))
		j.Image = func(_ context.Context, of runners.Image) (engine.Image, error) {
			return engine.Image{ID: "made of " + of.Digest}, nil
		}
		job, err := j.For(s.Context(), runners.Runner{ID: 1, ScaleSetID: 1, Profile: "JAVA", Image: first, Size: runners.Resources{NanoCPUs: 1e9, MemoryBytes: 1 << 30, SwapBytes: 7}})
		s.must(err)
		if l := job.Limits; job.Image.ID != "made of 1" || l.Processors != 1e9 || l.Memory != 1<<30 || l.Swap != 7 {
			s.Errorf("the job is %+v", job)
		}
	})
}

// TestAJobThatCannotBeMadeSaysWhy, with no word of what its profile hides, and that it is no fault of
// the image. No start waits for ever for an engine that hangs. The networks are asked last: from then
// on somebody keeps a gateway up to date.
func TestAJobThatCannotBeMadeSaysWhy(t *testing.T) {
	t.Parallel()
	broken := errors.New("somebody pulled its plug")
	images := func(s *stand, j *jobs) {
		j.Image = func(ctx context.Context, _ runners.Image) (engine.Image, error) {
			return s.engine.Image(ctx, s.job.Image.ID)
		}
	}
	for name, tc := range map[string]struct {
		profile string // or linux
		breaks  func(s *stand, j *jobs)
		says    string
		volumes int  // that the machine has then
		aside   bool // the state gives its volume to nobody any more
	}{
		"its profile left the configuration": {profile: "gone", says: "the profile gone is not in the configuration"},
		"a file of its profile is wrong":     {profile: "java", says: "the files of the profile java: runpool.yaml:7:5: profiles[1].files: it is a folder"},
		"its image was removed": {breaks: func(s *stand, j *jobs) {
			images(s, j)
			s.must(s.engine.RemoveImage(s.Context(), s.job.Image.ID))
		}, says: "the image of the job: "},
		"nothing is heard of its image": {breaks: func(s *stand, j *jobs) {
			images(s, j)
			s.engine.Break(enginetest.Image, enginetest.Never())
		}, says: "the image of the job: the machine had 1m0s for it"},
		"its volume is not written": {breaks: func(s *stand, _ *jobs) { s.store.Break(statetest.Writes, statetest.Always(broken)) },
			says: "the cache volume of the job: "},
		"its volume is not made": {breaks: func(s *stand, _ *jobs) { s.engine.Break(enginetest.MakeVolume, enginetest.Always(broken)) },
			says: "the cache volume of the job: somebody pulled its plug"},
		"nothing is heard of its volume": {breaks: func(s *stand, _ *jobs) { s.engine.Break(enginetest.MakeVolume, enginetest.Never()) },
			says: "the cache volume of the job: the machine had 1m0s for it"},
		"its volume is of somebody else": {breaks: func(s *stand, _ *jobs) {
			s.engine.Break(enginetest.MakeVolume, enginetest.Always(engine.ErrForeignResource))
		}, says: "the cache volume of the job: no job gets it any more: ", aside: true},
		"nor is that written": {breaks: func(s *stand, _ *jobs) {
			s.engine.Break(enginetest.MakeVolume, enginetest.Always(engine.ErrForeignResource))
			s.store.Break(statetest.Commits, statetest.Always(broken).After(1))
		}, says: "the cache volume of the job: " + engine.ErrForeignResource.Error() + "\n"},
		"the networks are not known": {breaks: func(_ *stand, j *jobs) {
			j.Reach = func(runners.Runner) (engine.Network, egress.Reach, error) {
				return engine.Network{}, egress.Reach{}, broken
			}
		}, says: "what the job may reach: somebody pulled its plug", volumes: 1},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.room = 16 << 30
				of := s.set("linux")
				r, err := s.write("runner-1", runners.Job, of)
				s.must(err)
				r.Profile = cmp.Or(tc.profile, r.Profile)
				s.files = map[string]config.Files{"java": wrong}
				linux, java, reached := whole("linux"), whole("java"), false
				linux.Env = []config.Variable{{Name: "TOKEN", Value: "a-hidden-value"}}
				java.Env = linux.Env
				j := s.jobs(linux, java)
				j.Reach = func(runners.Runner) (engine.Network, egress.Reach, error) {
					reached = true
					return s.job.Uplink, s.job.Reach, nil
				}
				j.Cache(of.id, true)
				if tc.breaks != nil {
					tc.breaks(s, j)
				}
				var job capsule.Job
				m := s.machine()
				m.Job = func(ctx context.Context, r runners.Runner) (capsule.Job, error) {
					var err error
					job, err = j.For(ctx, r)
					return job, err
				}
				_, err = m.Run(s.Context(), r, func(context.Context) (secret.Text, error) { return secret.Text{}, errors.New("it began") }, runners.Tell{})
				if err == nil || !strings.HasPrefix(err.Error(), tc.says) || strings.Contains(err.Error(), "a-hidden-value") ||
					errors.Is(err, runners.ErrUnfit) || errors.Is(err, runners.ErrNotThere) {
					s.Errorf("the error is %v; want %q", err, tc.says)
				}
				if volumes := s.made(); !reflect.ValueOf(job).IsZero() || reached || len(volumes) != tc.volumes {
					s.Errorf("the job is %+v, the networks were asked: %t, and the machine has the volumes %v", job, reached, volumes)
				}
				s.must(s.store.View(s.Context(), func(v *state.View) error {
					volumes, err := v.Volumes()
					if aside := slices.ContainsFunc(volumes, func(one state.Volume) bool { return one.Retiring }); aside != tc.aside {
						s.Errorf("the state has the volumes %+v; want one set aside: %t", volumes, tc.aside)
					}
					return err
				}))
			})
		})
	}
}

// wrong is what is read of a profile that has a wrong file.
var wrong = config.Files{Err: document.Problems{{Place: document.Place{File: "runpool.yaml", Line: 7, Column: 5}, Field: "profiles[1].files", What: "it is a folder"}}}

// TestAProbeIsMadeAsAJobOfItsProfile. One that a scale set starts, to see whether its jobs begin, has
// the cache volume that they get. One of no scale set tries an image for a profile, and is of no
// repository that has any.
func TestAProbeIsMadeAsAJobOfItsProfile(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.room = 16 << 30
		of := s.set("linux")
		p := whole("linux")
		p.Env = []config.Variable{{Name: "A", Value: "1"}}
		j := s.jobs(p)
		j.Cache(of.id, true)
		probe, err := s.write("runner-1", runners.Probe, of)
		s.must(err)
		job, err := j.For(s.Context(), probe)
		s.must(err)
		if job.Cache == "" || len(job.Variables) != 1 {
			s.Errorf("the probe of a set is made for %+v", job)
		}
		job, err = j.For(s.Context(), runners.Runner{ID: 2, Name: "runner-2", Purpose: runners.Probe, Profile: "linux", Image: s.image, Size: probe.Size})
		s.must(err)
		if job.Cache != "" || len(job.Variables) != 1 || job.Uplink.ID == "" {
			s.Errorf("the probe of no set is made for %+v", job)
		}
	})
}

// TestWhatAProfileHidesIsToldByNobody: the value of a variable and what is in a file go into the
// capsule, and stand in no line of the log, no error, no row and nothing that the engine shows of a
// container, whether the runner has its job or cannot begin.
func TestWhatAProfileHidesIsToldByNobody(t *testing.T) {
	t.Parallel()
	const value, content = "the-value-of-a-variable", "the-content-of-a-file"
	for name, call := range map[string]enginetest.Call{"it has its job": "", "its files are refused": enginetest.Copy, "it does not start": enginetest.Start} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.log = slog.New(slog.NewTextHandler(s, &slog.HandlerOptions{Level: slog.LevelDebug}))
				s.room = 16 << 30
				if call != "" {
					s.engine.Break(call, enginetest.Always(errors.New("the engine refuses it")))
				}
				p := whole("linux")
				p.Env = []config.Variable{{Name: "TOKEN", Value: value}}
				s.files = map[string]config.Files{"linux": {Contents: []config.Content{{Path: "/etc/one", Data: secret.Hide(content)}}}}
				b := s.begin(p).keep()
				run := s.runs(time.Minute, "linux")
				s.pass(10 * time.Minute)
				if s.succeeded(run) != (call == "") || len(s.engine.Made()) == 0 {
					s.Errorf("the job is %+v, of %d containers", s.github.Job(run), len(s.engine.Made()))
				}
				told := fmt.Sprintf("%s %+v %+v %+v %+v", s.logged(), s.rows(), s.sets(), s.engine.Made(), s.engine.Left())
				for _, hidden := range []string{value, content} {
					if at := strings.Index(told, hidden); at >= 0 {
						s.Errorf("%q is told: %s", hidden, told[max(0, at-200):at])
					}
				}
				b.leave()
			})
		})
	}
}

// TestAStoppedJobHasTheTimeToEnd: its runner tells GitHub how it ended, which may take most of a
// minute. One that never ends is ended by the engine, before whoever stops it gives up.
func TestAStoppedJobHasTheTimeToEnd(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		cancels, ends time.Duration
		code          int
	}{
		"it cancels its job":  {50 * time.Second, 50 * time.Second, stopped},
		"it does not hear it": {day, time.Minute, 137}, // 128 and the number of SIGKILL
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.room, s.cancels = 16<<30, tc.cancels
				p := whole("linux")
				p.JobTimeout = 30 * time.Minute
				b := s.begin(p).keep()
				s.runs(2*time.Hour, "linux")
				s.until("a runner has the job", func() bool { return len(s.rows()) == 1 && s.rows()[1].State == state.RunnerRegistered })
				s.pass(40 * time.Minute)
				r := s.rows()[1]
				if late := r.FinishedAt.Sub(r.StopDueAt); r.ExitCode == nil || *r.ExitCode != tc.code || r.StopReason != runners.JobTimeout || late < tc.ends || late > tc.ends+time.Second {
					s.Errorf("%s after its time it finished as %+v; want the code %d after %s", late, r, tc.code, tc.ends)
				}
				if strings.Contains(s.logged(), "stop it") {
					s.Errorf("the log says %s", s.logged())
				}
				b.leave()
			})
		})
	}
}
