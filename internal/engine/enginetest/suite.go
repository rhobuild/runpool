// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// Host is an engine that is judged, and what is there for one case, which may
// take an image away.
type Host struct {
	Engine   engine.Engine
	Instance string // of this case alone

	// Guest is at GuestPath of two images that the machine has: one that came
	// from a registry, by its name with its digest, and one that came from none,
	// by its ID. The registry has the first one still, under a tag.
	Image, Tag, Untagged string
	Architecture         string // of both, and of the machine

	// Private is a tag of an image that the machine does not have. Its registry gives
	// it to PrivateUser with PrivatePassword alone, and has no other name in the host.
	Private string

	// Place makes a network or a volume by no call of the port, and whoever gives
	// it removes what it made.
	Place func(kind engine.ObjectKind, name string, labels map[string]string)

	// Lost gives the same engine by a way of its own, and what takes it away from
	// there once each call of the case waits for it. What that gives brings it back.
	Lost func(t *testing.T) (through engine.Engine, lose func() (back func()))

	// These are for RealSuite alone. Checked is an image with Guest whose health
	// check is Guest with GuestCheck, each tenth of a second. Bare runs the guest
	// of an image by no call of the port, as the engine does when nobody says more.
	Checked string
	Bare    func(t *testing.T, image string, does ...string) (code int)
}

// Suite holds an engine to what the port says of it. A bubble of testing/synctest
// has no tests inside, so on is asked once for each case.
func Suite(t *testing.T, on func(t *testing.T, judge func(t *testing.T, h Host))) {
	each(t, on, map[string]func(*testing.T, Host){
		"says what its machine is":                    saysItsMachine,
		"tells how a container ended":                 tellsHowOneEnded,
		"starts an image with no digest by its ID":    startsByID,
		"hears the standard output from a moment on":  hearsFromAMoment,
		"gives one line and no more":                  givesOneLine,
		"starts a container once":                     startsOnce,
		"copies nothing after the start":              copiesBeforeTheStart,
		"ends one that does not end by itself":        endsWhatDoesNotEnd,
		"ends each call with its context":             endsEachCall,
		"takes no loss of the engine for an end":      losesTheEngine,
		"runs a program in a gateway alone":           runsInAGateway,
		"goes on with a program that nobody awaits":   goesOnWithAProgram,
		"ends a program with its gateway":             endsAProgram,
		"ends the read of a flood":                    endsAFlood,
		"keeps no more of an output than its limit":   keepsSomeOutput,
		"refuses a container that Check refuses":      refusesWhatCheckRefuses,
		"says what is not there":                      saysWhatIsNotThere,
		"makes one uplink for an instance":            makesOneUplink,
		"opens the network of a job":                  opensAJobNetwork,
		"puts a container on the network of its own":  putsEachOnItsOwn,
		"tells the range of every network":            tellsEachRange,
		"tells of a new network":                      tellsOfNetworks,
		"keeps a volume that has a name":              keepsAVolume,
		"removes the work of a container with it":     removesItsWork,
		"lists what each instance has":                listsWhatIsOwned,
		"lists what an owner has":                     listsWhatAnOwnerHas,
		"leaves what has another owner":               leavesAnotherOwners,
		"pulls the image that was named and no other": pullsWhatWasNamed,
		"obtains a private image with its login":      obtainsAPrivateImage,
		"keeps an image that a container uses":        keepsAUsedImage,
	})
}

func each(t *testing.T, on func(t *testing.T, judge func(t *testing.T, h Host)), cases map[string]func(*testing.T, Host)) {
	t.Helper()
	for name, judge := range cases {
		t.Run(name, func(t *testing.T) {
			on(t, func(t *testing.T, h Host) {
				defer h.clean(t)
				judge(t, h)
			})
		})
	}
}

// clean takes away what a case made, and says what stays.
func (h Host) clean(t *testing.T) {
	ours := func() []engine.Object {
		all, err := h.Engine.Owned(t.Context(), engine.Owner{Instance: h.Instance})
		if err != nil {
			t.Errorf("list what the case made: %v", err)
		}
		return slices.DeleteFunc(all, func(o engine.Object) bool { return o.Owner.Part == "" })
	}
	if err := engine.RemoveAll(t.Context(), h.Engine, ours()); err != nil {
		t.Error(err)
	}
	if left := ours(); len(left) > 0 {
		t.Errorf("after the case there is still %+v", left)
	}
}

// proof is a container with no rights, whose program is the guest.
func (h Host) proof(name string, does ...string) engine.Container {
	return engine.Container{
		Name: h.Instance + "-" + name, Owner: engine.Owner{Instance: h.Instance, Part: engine.PartProof},
		Image: h.Image, Program: append([]string{GuestPath}, does...), Rights: engine.RightsNone,
		Limits: engine.Limits{Processors: engine.Processor, Memory: 128 << 20, Processes: 64, Log: 1 << 20, Stop: time.Second},
	}
}

// gateway is one of a runner, which waits.
func (h Host) gateway(runner string) engine.Container {
	c := h.proof(runner, "waits")
	c.Owner.Part, c.Owner.Runner, c.Rights, c.ReadOnly = engine.PartGateway, runner, engine.RightsGateway, true
	return c
}

func (h Host) make(t *testing.T, c engine.Container) (id string) {
	t.Helper()
	id, err := h.Engine.Create(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (h Host) start(t *testing.T, c engine.Container) (id string) {
	t.Helper()
	id = h.make(t, c)
	if err := h.Engine.Start(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	return id
}

// inTime ends what an engine that breaks a promise never would. With no limit the
// fake stops every test of the package there, and a real engine the whole run.
func inTime(t *testing.T) context.Context {
	t.Helper()
	ctx, done := context.WithTimeout(t.Context(), 5*time.Minute)
	t.Cleanup(done)
	return ctx
}

func (h Host) wait(t *testing.T, id string) engine.State {
	t.Helper()
	state, err := h.Engine.Wait(inTime(t), id)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// hearsReady waits for the first word of a guest, which it says once it can be
// told to stop.
func (h Host) hearsReady(t *testing.T, id string) {
	t.Helper()
	h.hears(t, id, ready, time.Time{})
}

// hears waits for a line that a container writes from a moment on.
func (h Host) hears(t *testing.T, id, want string, since time.Time) {
	t.Helper()
	ctx, enough := context.WithCancel(inTime(t))
	defer enough()
	if _, err := h.Engine.Output(ctx, id, since, plenty, func(line []byte) {
		if string(line) == want {
			enough()
		}
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("it did not say %q: %v", want, err)
	}
}

// said is all that a container wrote from a moment on, once it ended.
func (h Host) said(t *testing.T, id string, since time.Time) (lines []string) {
	t.Helper()
	dropped, err := h.Engine.Output(inTime(t), id, since, plenty, func(line []byte) { lines = append(lines, string(line)) })
	if err != nil || dropped != 0 {
		t.Fatalf("the output ended with %v, and %d bytes were dropped", err, dropped)
	}
	return lines
}

var plenty = engine.Bound{Line: 1 << 10, Bytes: 1 << 20}

// owned is what an instance has of one kind.
func (h Host) owned(t *testing.T, instance string, kind engine.ObjectKind) []engine.Object {
	t.Helper()
	all, err := h.Engine.Owned(t.Context(), engine.Owner{Instance: instance})
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(all, func(o engine.Object) bool { return o.Kind != kind })
}
