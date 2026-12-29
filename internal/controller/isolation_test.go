// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/disk"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/isolation"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// host is what the state says of the machine.
func (s *stand) host() (now state.Host) {
	s.Helper()
	s.must(s.store.View(s.Context(), func(v *state.View) (err error) { now, err = v.Host(); return err }))
	return now
}

// TestNoJobRunsBeforeTheMachineWasChecked and passed. One that hangs is cut, and each that did not pass
// is made again. What the last verdict found is shown while the machine cannot be checked, also by the
// next controller and when a disk was shown before it.
func TestNoJobRunsBeforeTheMachineWasChecked(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		run := s.runs(time.Minute, "linux")
		waits := func(after time.Duration, code, why string) state.Host {
			s.Helper()
			s.pass(after)
			now := s.host()
			if now.Admission.Code != code || !strings.Contains(now.Admission.Message, why) || !s.github.Job(run).Assigned.IsZero() {
				s.Errorf("instead of %s for %q the machine is %+v, and its job %+v", code, why, now.Admission, s.github.Job(run))
			}
			return now
		}
		parts, times, free := s.parts(s.asked()), new(atomic.Int32), new(atomic.Int64)
		free.Store(50 * gib)
		parts.Disks = func(context.Context) ([]disk.Space, error) {
			return []disk.Space{space(free.Load(), root, inDir)}, nil
		}
		parts.Check = func(ctx context.Context, _ capsule.Maker, _ isolation.Asked) (v isolation.Verdict, err error) {
			switch times.Add(1) {
			case 1:
				<-ctx.Done()
				return v, ctx.Err()
			case 2:
				v.Failures = []isolation.Failure{{Property: isolation.HostHearsNoJob, Text: "a job reached 192.168.1.7:22"}}
			case 3, 4:
				return v, errors.New("a probe did not say its place")
			default:
				v.Unheard = []string{"udp over IPv6"}
			}
			return v, nil
		}
		p := s.run(parts)
		waits(4*time.Minute, starting, "has not been checked")
		waits(90*time.Second, isolationUnchecked, "of the profile linux, which has to reach github.com:443: the probe did not end in 5m0s")
		found := waits(time.Minute, isolationFailed, "host_hears_no_job: a job reached 192.168.1.7:22")
		if !slices.Equal(found.IsolationFailures, []string{"host_hears_no_job"}) || found.CheckedIsolationMode != string(config.None) {
			s.Errorf("the last check is %+v", found)
		}
		free.Store(10 * gib)
		waits(time.Minute, diskLow, "")
		p.leaves()
		free.Store(50 * gib)
		p = s.run(parts)
		if waits(30*time.Second, isolationFailed, "host_hears_no_job"); times.Load() != 3 {
			s.Errorf("the machine was checked %d times", times.Load())
		}
		s.pass(9 * time.Minute)
		if now := s.host(); !s.succeeded(run) || len(now.IsolationFailures) > 0 || !slices.Equal(now.IsolationUnheard, []string{"udp over IPv6"}) {
			s.Errorf("once it passed the machine is %+v, and its job %+v", now, s.github.Job(run))
		}
		p.leaves()
	})
}

// replaced is an engine that an update puts in the place of another one, whose containers go on.
type replaced struct {
	engine.Engine
	by atomic.Pointer[engine.Facts]
}

func (e *replaced) Facts(ctx context.Context) (engine.Facts, error) {
	if now := e.by.Load(); now != nil {
		return *now, nil
	}
	return e.Engine.Facts(ctx)
}

// TestAnEngineThatBecameAnotherOneEndsTheController in order, and the next one judges the machine by it
// while the jobs go on. One that does not answer for a while is still the same.
func TestAnEngineThatBecameAnotherOneEndsTheController(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		parts, updated := s.parts(s.asked()), &replaced{Engine: s.engine}
		parts.Engine = updated
		s.engine.Inside(engine.Self{Image: engine.Image{ID: s.maker.Image}, OnMachine: true})
		p := s.run(parts)
		run := s.runs(15*time.Minute, "linux")
		s.pass(time.Minute)
		mend := s.engine.Break(enginetest.Facts, enginetest.Always(engine.ErrUnavailable))
		s.pass(3 * time.Minute)
		mend()
		if now := s.admitted(); len(p.ended) > 0 || now.State != state.AdmissionOpen {
			s.Fatalf("the engine was away, and the machine is %+v. The log says\n%s", now, s.logged())
		}
		less := enginetest.Machine()
		less.Outlives = true
		less.Memory -= 1 << 30
		updated.by.Store(&less)
		if s.pass(3 * time.Minute); len(p.ended) > 0 {
			s.Fatalf("a machine that gave some memory back to its host ended the controller: %v", <-p.ended)
		}
		updated.by.Store(&engine.Facts{Name: "podman", Version: "29.11.0", ID: "another", Kernel: "7.1.0", Firewall: "nftables", Architecture: "arm64",
			Cgroups: 1, Processors: 4 * engine.Processor, Memory: 16 << 30, Rootless: true, Remapped: true})
		err := p.ends(2 * time.Minute)
		for _, what := range []string{"podman", "29.11.0", "its ID", "7.1.0", "nftables", "arm64", "cgroups was 2 and is 1", "processors was 8 and is 4",
			"32GiB and is 16GiB", "rootless mode was off and is on", "userns-remap was off and is on", "live-restore was on and is off"} {
			if err == nil || !strings.Contains(err.Error(), what) {
				s.Errorf("it does not say %q, and ended with: %v", what, err)
			}
		}
		if !strings.Contains(s.logged(), "restart policy") {
			s.Error("nothing says that Docker may not start this container again")
		}
		p.dies()
		later := enginetest.Machine()
		later.Version, later.Memory = "29.11.0", 16<<30
		updated.by.Store(&later)
		if now := s.admitted(); now.Code != isolationUnchecked {
			s.Errorf("the machine is %+v", now)
		}
		p = s.run(parts)
		s.pass(15 * time.Minute)
		if now := s.host(); !s.succeeded(run) || now.Admission.State != state.AdmissionOpen || now.Engine.Version != later.Version {
			s.Errorf("the machine is %+v, and its job %+v", now, s.github.Job(run))
		}
		p.leaves()
	})
}

// TestAStopThatCutsACheckIsNoFault of the machine, which the state would show until the next check.
func TestAStopThatCutsACheckIsNoFault(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		parts := s.parts(s.asked())
		parts.Check = func(ctx context.Context, _ capsule.Maker, _ isolation.Asked) (v isolation.Verdict, err error) {
			<-ctx.Done()
			return v, ctx.Err()
		}
		p := s.run(parts)
		s.pass(time.Minute)
		p.leaves()
		if now := s.admitted(); now.Code != stopping {
			s.Errorf("the stop left the machine %+v", now)
		}
	})
}

// TestAFailureIsNotForgotten though the state took nothing when it was found, and an engine that became
// another one was shown after it. The next controller cannot check the machine.
func TestAFailureIsNotForgotten(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		parts, updated, found := s.parts(s.asked()), &replaced{Engine: s.engine}, "a job reached 192.168.1.7:22"
		parts.Engine = updated
		mend := func() {}
		parts.Check = func(context.Context, capsule.Maker, isolation.Asked) (v isolation.Verdict, err error) {
			mend = s.store.Break(statetest.Writes, statetest.Always(errDisk))
			v.Failures = []isolation.Failure{{Property: isolation.HostHearsNoJob, Text: found}}
			return v, nil
		}
		p := s.run(parts)
		if s.pass(30 * time.Second); !strings.Contains(s.logged(), found) {
			s.Errorf("the state takes nothing, and the log says\n%s", s.logged())
		}
		mend()
		s.pass(10 * time.Second)
		later := enginetest.Machine()
		later.Version = "29.11.0"
		updated.by.Store(&later)
		if err := p.ends(2 * time.Minute); err == nil {
			s.Error("another engine ended nothing")
		}
		p.dies()
		parts.Check = func(context.Context, capsule.Maker, isolation.Asked) (v isolation.Verdict, err error) {
			return v, errors.New("nothing outside answers")
		}
		p = s.run(parts)
		s.pass(time.Minute)
		if now := s.admitted(); now.Code != isolationFailed || !strings.Contains(now.Message, "host_hears_no_job") {
			s.Errorf("the machine is %+v", now)
		}
		p.leaves()
	})
}

// TestTheMachineIsCheckedAsAJobThatReachesItsServer: with another profile, or asked for another address, a
// machine whose jobs work would stay closed. It is looked again, since the machine may leave a network.
func TestTheMachineIsCheckedAsAJobThatReachesItsServer(t *testing.T) {
	t.Parallel()
	const (
		private, second = "192.168.1.9", "acme.ghe.com" // of the servers, and the second is that of the profile other
		public, inside  = "9.9.9.9:3128", private + ":3128"
		behind          = "ghcr.io/acme/behind:1" // an image that names the public proxy
		left            = "8.8.8.9"               // a server on a network that the machine has for its first minute
	)
	type change = func(p *config.Profile)
	sets := func(name, value string) change {
		return func(p *config.Profile) { p.Env = append(p.Env, config.Variable{Name: name, Value: value}) }
	}
	image := func(name string) change { return func(p *config.Profile) { p.Image = name } }
	opens := func(p *config.Profile) { p.AllowPrivateCIDRs = []netip.Prefix{lan} }
	other := func(p *config.Profile) { p.Name = "other" }
	proxied, inner := sets("HTTPS_PROXY", "http://user:word@"+public), sets("HTTPS_PROXY", "http://"+inside)
	for name, tc := range map[string]struct {
		server           string
		small, large     []change
		profile, outside string // of the check, or none and what is wrong
	}{
		"the smallest one":                         {"github.com", nil, nil, "small", "github.com:443"},
		"the smallest one goes by a proxy":         {"github.com", []change{proxied}, nil, "large", "github.com:443"},
		"each goes by a proxy":                     {"github.com", []change{proxied}, []change{proxied}, "small", public},
		"the smallest one has no proxy for it":     {"github.com", []change{proxied, sets("no_proxy", "github.com")}, nil, "small", "github.com:443"},
		"its image names a proxy":                  {"github.com", []change{image(behind)}, []change{image(behind)}, "small", public},
		"a profile takes that of its image away":   {"github.com", []change{image(behind)}, []change{image(behind), sets("https_proxy", "")}, "large", "github.com:443"},
		"no_proxy names its range":                 {private, []change{proxied, sets("no_proxy", private+",192.168.0.0/16")}, []change{proxied, sets("no_proxy", private)}, "small", public},
		"no_proxy has a star or another port":      {second, []change{proxied, sets("no_proxy", "*.ghe.com,"+second+":8443")}, []change{proxied}, "small", public},
		"no_proxy names what is above it":          {second, []change{proxied, sets("no_proxy", "ghe.com")}, nil, "small", second + ":443"},
		"a private proxy that one opens":           {"github.com", []change{inner}, []change{inner, opens}, "large", inside},
		"a private proxy that nobody opens":        {"github.com", []change{inner}, []change{inner}, "", inside},
		"a private server that one opens":          {private + ":8443", nil, []change{opens}, "large", private + ":8443"},
		"a server where the machine was":           {left, nil, nil, "small", left + ":443"},
		"a private server that nobody opens":       {private, nil, nil, "", private + ":443"},
		"the smallest one is of another server":    {"github.com", []change{other}, []change{proxied}, "large", public},
		"nobody opens the first server":            {private, []change{other}, nil, "other", second + ":443"},
		"no job of the first server has its image": {"github.com", []change{other}, []change{image("ghcr.io/acme/lost:1")}, "other", second + ":443"},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				f := s.asked()
				small, large := whole("small"), whole("large")
				small.Memory = 2 << 30
				for _, change := range tc.small {
					change(&small)
				}
				for _, change := range tc.large {
					change(&large)
				}
				at := func(host string) []address.Address {
					return []address.Address{{Scope: address.Repository, Host: host, Owner: "acme", Repository: "app", URL: "https://" + host + "/acme/app"}}
				}
				f.Profiles = []config.Profile{large, small}
				f.Targets = []config.Target{{URLs: at(tc.server), Credential: "token", Profiles: []string{"large", "small"}},
					{URLs: at(second), Credential: "token", Profiles: []string{"other"}}}
				parts, start := s.parts(f), time.Now()
				parts.Networks = func(context.Context) (hostnet.Networks, error) {
					now := hostnet.Networks{Own: here, Others: []netip.Prefix{lan}}
					if time.Since(start) < time.Minute {
						now.Others = append(now.Others, depot)
					}
					return now, nil
				}
				publish := func(tag string, variables ...string) string {
					return s.engine.Publish(tag, engine.Image{Architecture: "amd64", User: "runner", Folder: "/home/runner", Variables: variables},
						map[string]enginetest.Program{protocol.HelperPath: s.helper}, nil)
				}
				publish(behind, "https_proxy=http://"+public)
				parts.Image = publish("ghcr.io/actions/runner:2")
				profile, outside := "", ""
				parts.Check = func(_ context.Context, _ capsule.Maker, a isolation.Asked) (v isolation.Verdict, err error) {
					for _, r := range s.rows() {
						if r.Name == a.Job.Runner {
							profile = r.Profile
						}
					}
					outside = a.Outside
					return v, nil
				}
				p := s.run(parts)
				s.pass(5 * time.Minute)
				if now := s.host(); tc.profile == "" {
					if now.Admission.Code != isolationUnchecked || !strings.Contains(now.Admission.Message, tc.outside) || !now.IsolationCheckedAt.IsZero() {
						s.Errorf("no job may reach %s, and the machine is %+v", tc.outside, now)
					}
				} else if profile != tc.profile || outside != tc.outside {
					s.Errorf("it was checked as a job of %q that reaches %q; want %q and %q. The machine is %+v", profile, outside, tc.profile, tc.outside, now.Admission)
				}
				p.leaves()
			})
		})
	}
}

// TestTheGatewayOfACheckKeepsItsPolicy while the networks of the machine change, or the check would judge
// another one than it tries. The jobs follow them meanwhile.
func TestTheGatewayOfACheckKeepsItsPolicy(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.guided()
		parts, changed := s.parts(s.asked()), new(atomic.Bool)
		parts.Networks = func(context.Context) (hostnet.Networks, error) {
			if changed.Load() {
				return hostnet.Networks{Own: here, Others: []netip.Prefix{lan, depot}}, nil
			}
			return hostnet.Networks{Own: here, Others: []netip.Prefix{lan}}, nil
		}
		parts.Check = func(ctx context.Context, m capsule.Maker, a isolation.Asked) (v isolation.Verdict, err error) {
			a.Job.Limits.Stop = 5 * time.Second
			opened, err := m.Open(ctx, a.Job, "tried")
			if err != nil {
				return v, err
			}
			before := s.gateways.Of(opened.Range).Reach
			changed.Store(true)
			<-time.After(3 * time.Minute)
			if after := s.gateways.Of(opened.Range).Reach; len(before.Closed) == 0 || !sameReach(before, after) {
				s.Errorf("its gateway began with %v, and has %v", before, after)
			}
			if now := s.host(); !slices.Contains(now.HostCIDRs, depot) {
				s.Errorf("the networks that are closed to the jobs are %v", now.HostCIDRs)
			}
			return v, nil
		}
		p := s.run(parts)
		s.pass(5 * time.Minute)
		if now := s.admitted(); now.State != state.AdmissionOpen {
			s.Errorf("the machine is %+v, and the log says\n%s", now, s.logged())
		}
		p.leaves()
	})
}
