// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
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
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// given is in all that the profile of a job gives, and in nothing that is told.
const given = "a-mark-of-the-profile"

func TestAJobRunsAndLeavesNothing(t *testing.T) {
	play(t, nil, nil, func(t *testing.T, s *stage) {
		state, err := s.run(t, "23 after 2m")
		if err != nil || state.Code != 23 {
			t.Fatalf("it ended with %d, %v", state.Code, err)
		}
		if !slices.Equal(s.asked, []string{"2.339.1"}) || s.busy != 1 {
			t.Errorf("a credential was asked for %q, and it was busy %d times", s.asked, s.busy)
		}
		if said := strings.Join(s.trouble, "\n"); strings.Contains(said, mark) || !strings.Contains(said, protocol.LateWord.String()) || !strings.Contains(said, "some of it nobody heard") {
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

// TestEachContainerIsGivenItsPart: what it is made as and what it is told, which together are
// the room of the job, and nothing of a profile where the engine shows it. An image that names
// no user is of root.
func TestEachContainerIsGivenItsPart(t *testing.T) {
	for user, as := range map[string]string{"runner": "runner", "": "root"} {
		var policy []byte
		var order protocol.Order
		files := map[string]string{}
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
			for _, one := range order.Files {
				content, err := fs.ReadFile(p.Files, strings.TrimPrefix(one.From, "/"))
				files[one.To] = fmt.Sprintf("%q, a program: %t, %v", content, one.Execute, err)
			}
			return goodCapsule(ctx, p)
		}
		play(t, guide, inside, func(t *testing.T, s *stage) {
			s.job.Image.User = user
			s.job.Variables = []secret.Text{secret.Hide("PATH=/opt/bin"), secret.Hide("GIVEN=" + given)}
			s.job.Files = []File{{Path: "/etc/a", Content: secret.Hide("\x00\xff\n" + given)}, {Path: "/etc/empty"}, {Path: "/etc/run", Content: secret.Hide(given), Execute: true}}
			if _, err := s.run(t, "0 after 1s"); err != nil {
				t.Fatal(err)
			}
			closed := s.its(t, "one", "r1", engine.PartNetwork)
			made, whole := s.Made(), s.job.Limits
			want := []engine.Container{{
				Name: "runpool-one-r1-gateway", Owner: engine.Owner{Instance: "one", Part: engine.PartGateway, Runner: "r1"}, Image: s.maker.Image,
				Program: []string{"/runpool-helper", "gateway"}, Rights: engine.RightsGateway, Settings: gateway.Settings(), ReadOnly: true, Input: true,
				Limits: engine.Limits{Processors: 500_000_000, Memory: 128 << 20, Processes: 128, Log: 1 << 20, Stop: whole.Stop, Parent: whole.Parent},
			}, {
				Name: "runpool-one-r1-capsule", Owner: engine.Owner{Instance: "one", Part: engine.PartCapsule, Runner: "r1"}, Image: s.job.Image.ID,
				Program: []string{"/runpool/helper", "capsule"}, Rights: engine.RightsJob, Wall: s.job.Wall, Network: closed.ID, Input: true,
				Volumes: map[string]string{"/var/lib/docker": "", "/cache": "lane"}, Limits: engine.Limits{
					Processors: whole.Processors - 500_000_000, Memory: whole.Memory - 128<<20, Swap: whole.Swap,
					Processes: whole.Processes - 128, Log: whole.Log - 1<<20, Stop: whole.Stop, Parent: whole.Parent,
				},
			}}
			if !reflect.DeepEqual(made, want) {
				t.Errorf("these are made:\n%+v\nwant:\n%+v", made, want)
			}
			routes, err := gateway.DecodePolicy(policy)
			if told := (gateway.Policy{Version: 1, Job: closed.Range, Uplink: s.job.Uplink.Range, Reach: s.job.Reach}); err != nil || !reflect.DeepEqual(routes, told) {
				t.Errorf("the gateway is told %+v, %v; want %+v", routes, err, told)
			}
			if got, want := order.AllVariables(), []string{"PATH=/bin", "PATH=/opt/bin", "GIVEN=" + given}; !slices.Equal(got, want) {
				t.Errorf("its variables are %q, and not %q", got, want)
			}
			if want := map[string]string{
				"/etc/a": `"\x00\xff\n` + given + `", a program: false, <nil>`, "/etc/empty": `"", a program: false, <nil>`, "/etc/run": `"` + given + `", a program: true, <nil>`,
			}; !reflect.DeepEqual(files, want) {
				t.Errorf("its files are %v, and not %v", files, want)
			}
			order.Overrides, order.Files = nil, nil
			if told := (protocol.Order{
				Version: 1, Gateway: closed.Range.Addr().Next().Next(), User: as, Folder: "/home/runner", Variables: []string{"PATH=/bin"},
				Runner: []string{"/home/runner/run.sh"}, Listener: "/home/runner/bin/Runner.Listener", Cache: "/cache", Wait: 300,
			}); !reflect.DeepEqual(order, told) {
				t.Errorf("the capsule is told %+v, want %+v", order, told)
			}
			if shown := fmt.Sprintf("%+v %+v", made, s.Left()); strings.Contains(shown, given) || strings.Contains(shown, "/opt/bin") {
				t.Errorf("the engine shows of it %s", shown)
			}
		})
	}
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
		itself, lacks bool // the capsule says why, and that its image lacks something
	}{
		"a network whose answer is lost": {call: enginetest.OpenJobNetwork, fault: enginetest.Done(1, broken), why: "a planted error"},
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
		"an image that lacks":            {inside: says(protocol.Word{Word: protocol.Lacks, Names: []string{"dockerd", "git"}}, protocol.NoRunner), why: "the capsule is not ready: its image has not all that a job needs: dockerd, git", itself: true, lacks: true},
		"a capsule that fails":           {inside: says(protocol.Word{Word: protocol.Failed, Why: "Docker fell"}, protocol.NoRunner), why: "the capsule is not ready: Docker fell", itself: true},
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
				if err == nil || !strings.Contains(err.Error(), c.why) || errors.Is(err, ErrUnready) != c.itself || errors.Is(err, ErrLacks) != c.lacks {
					t.Errorf("it says %v, want %q, that the capsule said so: %t, and that its image lacks something: %t", err, c.why, c.itself, c.lacks)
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

// TestASlowEngineHidesNothing: a gateway that fails is told with its reason, though the engine
// still answers to its policy, and the capsule that was being made then does not come while all
// is removed.
func TestASlowEngineHidesNothing(t *testing.T) {
	play(t, says(protocol.Word{Word: protocol.Failed, Why: "no rules"}, 1), nil, func(t *testing.T, s *stage) {
		s.maker.Engine = slow{s.Engine}
		if _, err := s.run(t, "0 after 1s"); err == nil || !strings.Contains(err.Error(), "the gateway: no rules") || len(s.asked) != 0 {
			t.Errorf("it asked for %d credentials, and says %v", len(s.asked), err)
		}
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
