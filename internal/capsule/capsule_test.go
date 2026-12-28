// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

func TestAJobRunsAndLeavesNothing(t *testing.T) {
	play(t, nil, nil, func(t *testing.T, s *stage) {
		state, err := s.run(t, "23 after 2m")
		if err != nil || state.Code != 23 {
			t.Fatalf("it ended with %d, %v", state.Code, err)
		}
		if !slices.Equal(s.asked, []string{"2.339.1"}) || s.busy != 1 {
			t.Errorf("a credential was asked for %q, and it was busy %d times", s.asked, s.busy)
		}
		if said := strings.Join(s.trouble, "\n"); strings.Contains(said, mark) || !strings.Contains(said, protocol.LateWord.String()) {
			t.Errorf("of what the job writes this is told: %q", said)
		}
		told := len(s.trouble)
		s.clean(t)
		synctest.Wait()
		if len(s.trouble) != told {
			t.Errorf("after the end of the job this is told: %q", s.trouble[told:])
		}
	})
}

// TestTheTwoContainersShareTheRoomOfTheJob: what a machine gives to a job is what both take.
func TestTheTwoContainersShareTheRoomOfTheJob(t *testing.T) {
	play(t, nil, nil, func(t *testing.T, s *stage) {
		if _, err := s.run(t, "0 after 1s"); err != nil {
			t.Fatal(err)
		}
		both := engine.Limits{Stop: s.job.Limits.Stop, Parent: s.job.Limits.Parent}
		for _, one := range s.Made() {
			both.Processors += one.Limits.Processors
			both.Memory += one.Limits.Memory
			both.Swap += one.Limits.Swap
			both.Processes += one.Limits.Processes
			both.Log += one.Limits.Log
			if one.Limits.Stop != both.Stop || one.Limits.Parent != both.Parent {
				t.Errorf("%s has %+v", one.Name, one.Limits)
			}
		}
		if both != s.job.Limits {
			t.Errorf("both have %+v, and the job %+v", both, s.job.Limits)
		}
	})
}

// TestEachContainerIsGivenItsPart: what it is made as, and what it is told.
func TestEachContainerIsGivenItsPart(t *testing.T) {
	for user, as := range map[string]string{"runner": "runner", "": "root"} {
		var policy []byte
		var order protocol.Order
		guide := func(ctx context.Context, p enginetest.Process) int {
			var err error
			if policy, err = bufio.NewReader(p.In).ReadBytes('\n'); err != nil {
				return 1
			}
			p.In = bytes.NewReader(policy)
			return goodGateway(ctx, p)
		}
		inside := func(ctx context.Context, p enginetest.Process) int {
			text, err := fs.ReadFile(p.Files, strings.TrimPrefix(protocol.Path, "/"))
			if err == nil {
				order, err = protocol.Decode(text)
			}
			if err != nil {
				return 1
			}
			return goodCapsule(ctx, p)
		}
		play(t, guide, inside, func(t *testing.T, s *stage) {
			s.job.Image.User = user
			if _, err := s.run(t, "0 after 1s"); err != nil {
				t.Fatal(err)
			}
			var closed engine.Network
			ranges, err := s.Ranges(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for _, one := range s.Left() {
				if one.Owner.Part == engine.PartNetwork {
					closed = engine.Network{ID: one.ID, Range: ranges[len(ranges)-1]} // the one that was made last
				}
			}
			made := s.Made()
			if len(made) != 2 {
				t.Fatalf("%d containers are made", len(made))
			}
			want := []engine.Container{{
				Name: "runpool-one-r1-gateway", Owner: engine.Owner{Instance: "one", Part: engine.PartGateway, Runner: "r1"}, Image: s.maker.Image,
				Program: []string{"/runpool-helper", "gateway"}, Rights: engine.RightsGateway, Settings: gateway.Settings(), ReadOnly: true, Input: true,
				Limits: made[0].Limits, // another test has them
			}, {
				Name: "runpool-one-r1-capsule", Owner: engine.Owner{Instance: "one", Part: engine.PartCapsule, Runner: "r1"}, Image: s.job.Image.ID,
				Program: []string{"/runpool/helper", "capsule"}, Rights: engine.RightsJob, Wall: s.job.Wall, Network: closed.ID, Input: true,
				Volumes: map[string]string{"/var/lib/docker": "", "/cache": "lane"}, Limits: made[1].Limits,
			}}
			if !reflect.DeepEqual(made, want) {
				t.Errorf("these are made:\n%+v\nwant:\n%+v", made, want)
			}
			routes, err := gateway.DecodePolicy(policy)
			if told := (gateway.Policy{Version: 1, Job: closed.Range, Uplink: s.job.Uplink.Range, Reach: s.job.Reach}); err != nil || !reflect.DeepEqual(routes, told) {
				t.Errorf("the gateway is told %+v, %v; want %+v", routes, err, told)
			}
			if told := (protocol.Order{
				Version: 1, Gateway: closed.Range.Addr().Next().Next(), User: as, Folder: "/home/runner", Variables: []string{"PATH=/bin"},
				Runner: []string{"/home/runner/run.sh"}, Listener: "/home/runner/bin/Runner.Listener", Cache: "/cache", Wait: 300,
			}); !reflect.DeepEqual(order, told) {
				t.Errorf("the capsule is told %+v, want %+v", order, told)
			}
		})
	}
}

// TestAWallThatIsNotKnownStartsNothing, and is not another in silence.
func TestAWallThatIsNotKnownStartsNothing(t *testing.T) {
	play(t, nil, nil, func(t *testing.T, s *stage) {
		s.job.Wall = "another"
		if _, err := s.run(t, "0 after 1s"); err == nil || !strings.Contains(err.Error(), `the wall "another" is not known`) {
			t.Errorf("it says %v", err)
		}
	})
}

// says is a program that writes one word and ends.
func says(w protocol.Word, code int) enginetest.Program {
	return func(_ context.Context, p enginetest.Process) int {
		if protocol.Say(p.Out, w) != nil {
			return 1
		}
		return code
	}
}

// endsWith is a program that is ended after a time, with a code.
func endsWith(code int, after time.Duration, does enginetest.Program) enginetest.Program {
	return func(ctx context.Context, p enginetest.Process) int {
		ctx, end := context.WithTimeout(ctx, after)
		defer end()
		ended := make(chan struct{})
		go func() { defer close(ended); does(ctx, p) }()
		select {
		case <-ended:
		case <-ctx.Done():
		}
		return code
	}
}

// late is a program that begins after a time.
func late(after time.Duration, does enginetest.Program) enginetest.Program {
	return func(ctx context.Context, p enginetest.Process) int { <-time.After(after); return does(ctx, p) }
}

// waits is a program that says nothing and does not end by itself.
func waits(ctx context.Context, _ enginetest.Process) int { <-ctx.Done(); return 0 }

// TestAStartThatFailsAsksForNoCredential, says why, and leaves nothing once it is removed. What its
// image lacks is told from all that a machine may do to a good one.
func TestAStartThatFailsAsksForNoCredential(t *testing.T) {
	broken := errors.New("a planted error")
	for name, c := range map[string]struct {
		guide, inside enginetest.Program
		call          enginetest.Call
		fault         enginetest.Fault
		why           string
		lacks         bool
	}{
		"no network":                     {call: enginetest.OpenJobNetwork, fault: enginetest.Times(1, broken), why: "the network of the job: "},
		"a network whose answer is lost": {call: enginetest.OpenJobNetwork, fault: enginetest.Done(1, broken), why: "a planted error"},
		"no container":                   {call: enginetest.Create, fault: enginetest.Times(1, broken), why: "a planted error"},
		"one whose answer is lost":       {call: enginetest.Create, fault: enginetest.Done(1, broken), why: "a planted error"},
		"no files":                       {call: enginetest.Copy, fault: enginetest.Times(1, broken), why: "give the capsule its files: "},
		"no start":                       {call: enginetest.Start, fault: enginetest.Times(1, broken), why: "a planted error"},
		"no policy":                      {call: enginetest.Input, fault: enginetest.Times(1, broken), why: "give the gateway its policy: "},
		"nothing is heard":               {call: enginetest.Output, fault: enginetest.Always(broken), why: "it was not ready in 3m0s"},
		"a gateway that fails":           {guide: says(protocol.Word{Word: protocol.Failed, Why: "no rules"}, 1), why: "the gateway: no rules"},
		"a gateway that says nothing":    {guide: waits, why: "the gateway: it was not ready in 3m0s"},
		"a capsule that says nothing":    {inside: waits, why: "the capsule: it was not ready in 3m0s"},
		"a gateway that ends first":      {guide: endsWith(4, time.Second, goodGateway), inside: late(time.Minute, goodCapsule), why: "the gateway ended with 4"},
		"a capsule that ends first":      {guide: late(time.Minute, goodGateway), inside: endsWith(5, time.Second, goodCapsule), why: "the capsule ended with 5"},
		"an image that lacks":            {inside: says(protocol.Word{Word: protocol.Lacks, Names: []string{"dockerd", "git"}}, protocol.NoRunner), why: "the capsule: its image has not all that a job needs: dockerd, git", lacks: true},
		"a capsule that fails":           {inside: says(protocol.Word{Word: protocol.Failed, Why: "Docker fell"}, protocol.NoRunner), why: "the capsule: Docker fell"},
		"one that ends in silence":       {inside: func(context.Context, enginetest.Process) int { return 5 }, why: "the capsule: it ended with 5 and never said that it is ready"},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, c.guide, c.inside, func(t *testing.T, s *stage) {
				mend := func() {}
				if c.call != "" {
					mend = s.Break(c.call, c.fault)
				}
				began := time.Now()
				_, err := s.run(t, "0 after 1s")
				if err == nil || !strings.Contains(err.Error(), c.why) || errors.Is(err, ErrLacks) != c.lacks {
					t.Errorf("it says %v, want %q, and that its image lacks something: %t", err, c.why, c.lacks)
				}
				if len(s.asked) != 0 {
					t.Error("a credential was asked for")
				}
				if took := time.Since(began); took > readyTime {
					t.Errorf("it took %s", took)
				}
				mend()
				s.clean(t)
			})
		})
	}
}

// TestASlowEngineHidesNoEnd of a gateway, whether it took its policy or not.
func TestASlowEngineHidesNoEnd(t *testing.T) {
	fails := says(protocol.Word{Word: protocol.Failed, Why: "no rules"}, 1)
	refuses := func(ctx context.Context, p enginetest.Process) int {
		if _, err := bufio.NewReader(p.In).ReadBytes('\n'); err != nil {
			return 2
		}
		return fails(ctx, p)
	}
	for why, guide := range map[string]enginetest.Program{
		"the gateway ended with 4":                             endsWith(4, 2*time.Second, goodGateway),
		"the gateway: no rules":                                refuses,
		"the gateway: no rules\ngive the gateway its policy: ": fails,
	} {
		for range 10 { // Go chooses one of two things that are there.
			play(t, guide, nil, func(t *testing.T, s *stage) {
				s.maker.Engine = slow{s.Engine}
				if _, err := s.run(t, "0 after 1s"); err == nil || !strings.Contains(err.Error(), why) || len(s.asked) != 0 {
					t.Errorf("it asked for %d credentials, and says %v, want %q", len(s.asked), err, why)
				}
			})
		}
	}
}

// TestWhatTheEngineStillMakesIsRemoved: a gateway that fails ends no call that makes the
// capsule, or it would come after all was removed.
func TestWhatTheEngineStillMakesIsRemoved(t *testing.T) {
	play(t, says(protocol.Word{Word: protocol.Failed, Why: "no rules"}, 1), nil, func(t *testing.T, s *stage) {
		s.maker.Engine = slow{s.Engine}
		if _, err := s.run(t, "0 after 1s"); err == nil {
			t.Error("it runs with no gateway")
		}
		if err := s.maker.Remove(t.Context(), "one", "r1"); err != nil {
			t.Error(err)
		}
		time.Sleep(time.Minute) //nolint:forbidigo // the clock of the bubble
		s.clean(t)
	})
}

func TestAnImageOfAnotherArchitectureMakesNothing(t *testing.T) {
	play(t, nil, nil, func(t *testing.T, s *stage) {
		s.job.Image.Architecture = "arm64"
		if _, err := s.run(t, "0 after 1s"); err == nil || len(s.Made()) != 0 {
			t.Errorf("it made %d containers, and says %v", len(s.Made()), err)
		}
	})
}

func TestAControllerWithNoHelperStartsNothing(t *testing.T) {
	play(t, nil, nil, func(t *testing.T, s *stage) {
		s.maker.Files = fstest.MapFS{}
		_, err := s.run(t, "0 after 1s")
		if !errors.Is(err, fs.ErrNotExist) || s.Calls(enginetest.Start) != 0 || len(s.asked) != 0 {
			t.Errorf("it started %d containers, asked for %d credentials, and says %v", s.Calls(enginetest.Start), len(s.asked), err)
		}
	})
}

func TestWithNoCredentialNoJobBegins(t *testing.T) {
	play(t, nil, nil, func(t *testing.T, s *stage) {
		if _, err := s.run(t, ""); err == nil || s.busy != 0 {
			t.Errorf("it was busy %d times, and says %v", s.busy, err)
		}
		s.clean(t)
	})
}
