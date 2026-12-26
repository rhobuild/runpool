// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"io"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/engine"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/gateway"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
)

// The parts of the job of these tests, by their names at the engine.
var (
	capsuleName = Name("one", "capsule")
	gatewayName = Name("one", "gateway")
)

// life runs a job with an engine in memory and gives what the journal tells.
func life(t *testing.T, ctx context.Context, d *docker, past []Event, change func(*Task)) []Event {
	t.Helper()
	path := filepath.Join(t.TempDir(), JournalName)
	journal, _, err := OpenJournal(path, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	c := &Controller{
		task:    Task{Name: "one", Image: "image", Lane: "lane", Patience: 60, Limit: 3600, Plan: job.Plan{Do: job.Steps, Exit: 23}},
		journal: journal, engine: d, own: engine.Container{ID: "self", Image: "ours"}, root: ownRoot(t), broken: make(chan error, 1),
	}
	if change != nil {
		change(&c.task)
	}
	inner := d.input
	d.input = func(name, line string) {
		if events, err := ReadJournal(path); name == capsuleName && err == nil {
			if _, told := Find(events, Sent); !told {
				t.Error("the credential was given and the journal did not know it")
			}
		}
		inner(name, line)
	}
	if err := c.once(ctx, past); err != nil {
		t.Errorf("the controller ends with %v", err)
	}
	synctest.Wait()
	select {
	case err := <-c.broken:
		t.Errorf("something broke beside the job: %v", err)
	default:
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	events, err := ReadJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

// told is what a journal says, in short.
func told(events []Event) string {
	var all []string
	for _, event := range events {
		text := event.What
		if event.Word != nil {
			text += ":" + string(event.Word.Word)
		}
		all = append(all, text)
	}
	return strings.Join(all, " ")
}

func TestAJobGoesFromItsNetworkToItsRemoval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDocker()
		policy, credential := "", ""
		d.input = func(name, line string) {
			switch name {
			case gatewayName:
				policy = line
			case capsuleName:
				credential = line
			}
		}
		events := life(t, t.Context(), d, nil, nil)
		if want := "began said:ready routes made said:ready sent said:busy ended removed done"; told(events) != want {
			t.Errorf("the journal tells %s", told(events))
		}
		if ended, _ := Find(events, Ended); ended.Code == nil || *ended.Code != 23 || ended.Detail != "the gateway runs" {
			t.Errorf("it ended as %+v", ended)
		}
		if removed, _ := Find(events, Removed); len(removed.Left) > 0 || removed.Detail != "" {
			t.Errorf("what is left is %+v", removed)
		}
		if plan, err := job.ReadCredential(credential); err != nil || plan.Do != job.Steps || plan.Exit != 23 {
			t.Errorf("the job was told %+v, %v", plan, err)
		}
		// The gateway takes the policy, and it closes the engine's networks.
		taken, err := gateway.DecodePolicy([]byte(policy))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(taken.Closed, func(p netip.Prefix) bool { return p.String() == "10.4.0.0/16" }) ||
			!slices.ContainsFunc(taken.Closed, func(p netip.Prefix) bool { return p == taken.Uplink }) {
			t.Errorf("it closes %v", taken.Closed)
		}
		if order := d.done; slices.Index(order, "copy "+capsuleName) > slices.Index(order, "start "+capsuleName) ||
			slices.Index(order, "input "+gatewayName) > slices.Index(order, "create "+capsuleName) {
			t.Errorf("the order is %q", order)
		}
	})
}

func TestWhatDoesNotBeginLeavesNothing(t *testing.T) {
	for _, test := range []struct {
		name   string
		spoil  func(*docker)
		task   func(*Task)
		end    string
		detail string
		never  string
	}{
		{"the gateway never is ready", func(d *docker) { d.mute[gatewayName] = 2 }, nil, Failed, "it ended with 2", "create " + capsuleName},
		{"the image is for another machine", func(d *docker) { d.architecture = "other" }, nil, Failed, "for other", "network"},
		{"the image lacks something", func(d *docker) { d.mute[capsuleName] = 79 }, nil, Ended, "", "input " + capsuleName},
		{"the credential is never sent", func(d *docker) { d.jobTime = 0 }, func(task *Task) { task.Silent, task.Limit = true, 60 }, Failed, "deadline", "input " + capsuleName},
		{"the job is over its time", func(d *docker) { d.jobTime = 2 * time.Hour }, nil, Failed, "deadline", "nothing"},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := newDocker()
				test.spoil(d)
				events := life(t, t.Context(), d, nil, test.task)
				last, ok := Find(events, test.end)
				if !ok || !strings.Contains(last.Detail, test.detail) {
					t.Errorf("the journal tells %s, and %+v", told(events), last)
				}
				if d.did(test.never) {
					t.Errorf("it went on: %q", d.done)
				}
				if removed, ok := Find(events, Removed); !ok || len(removed.Left) > 0 || len(d.boxes) > 0 {
					t.Errorf("what is left is %+v", removed)
				}
			})
		})
	}
}

func TestAnEngineThatGoesAwayDoesNotEndTheJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDocker()
		d.awayAt, d.awayFor = time.Now().Add(time.Minute), 30*time.Second
		// What the capsule says after that is heard too, and still as a job's.
		time.AfterFunc(2*time.Minute, func() {
			d.boxes[capsuleName].said <- `{"word":"busy"}`
			d.boxes[capsuleName].said <- `{"word":"failed","why":"what a job says"}`
		})
		events := life(t, t.Context(), d, nil, nil)
		if want := "began said:ready routes made said:ready sent said:busy lost back said:busy said ended removed done"; told(events) != want {
			t.Errorf("the journal tells %s", told(events))
		}
		if ended, _ := Find(events, Ended); ended.Code == nil || *ended.Code != 23 {
			t.Errorf("it ended as %+v", ended)
		}
	})
}

func TestAControllerThatBeginsAgain(t *testing.T) {
	made := Event{What: Made, Container: capsuleName}
	for _, test := range []struct {
		name string
		past []Event
		end  string
		want string
	}{
		{"goes on with a job that has its credential", []Event{{What: Began}, made, {What: Sent}}, Ended, "resumed said:busy said ended removed done"},
		{"takes away one that has none", []Event{{What: Began}, made}, Failed, "resumed failed removed done"},
		{"takes away one that was never made", []Event{{What: Began}}, Failed, "resumed failed removed done"},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := newDocker()
				if _, err := d.Create(t.Context(), engine.Spec{Name: capsuleName}); err != nil {
					t.Fatal(err)
				}
				if err := d.Start(t.Context(), capsuleName); err != nil {
					t.Fatal(err)
				}
				one := d.boxes[capsuleName]
				one.said <- `{"word":"busy"}`
				one.said <- `{"word":"lacks","names":["what a job says"]}`
				time.AfterFunc(time.Minute, func() { d.end(one, 23) })
				events := life(t, t.Context(), d, test.past, nil)
				if told(events) != test.want {
					t.Errorf("the journal tells %s", told(events))
				}
				if ended, ok := Find(events, Ended); ok != (test.end == Ended) || ok && *ended.Code != 23 {
					t.Errorf("it ended as %+v", ended)
				}
				// Nobody gives a credential twice, nor to a job of before.
				if d.did("input") || d.did("create "+gatewayName) {
					t.Errorf("it did %q", d.done)
				}
			})
		})
	}
}

func TestAControllerThatIsToldToEndTouchesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDocker()
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Minute, cancel)
		events := life(t, ctx, d, nil, nil)
		if want := "began said:ready routes made said:ready sent said:busy"; told(events) != want {
			t.Errorf("the journal tells %s", told(events))
		}
		if d.did("remove") || !d.boxes[capsuleName].running {
			t.Errorf("it did %q", d.done)
		}
	})
}
