// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package doctor

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/isolation"
)

// Machine is the one on which a controller is to serve. This program runs there as the controller will,
// in a container like its own.
type Machine struct {
	Folder string // of the state
	// From gives the parts of a controller, as controller.From does.
	From func(ctx context.Context, f *config.File, dir string, log *slog.Logger) (controller.Parts, error)
}

// Look judges the machine for a configuration and the files of its profiles, or for none when that was refused,
// and what GitHub answers at the addresses of that configuration by the way that a controller there goes.
// It tells each finding as soon as it has it, and what is wrong with one part hides nothing of the others. The
// check that the controller makes of its machine comes last, since it takes minutes.
func (m Machine) Look(ctx context.Context, f *config.File, files []config.Files, tell func(Finding)) {
	// What a stop cuts says nothing of the machine.
	l := look{tell: func(one Finding) {
		if ctx.Err() == nil {
			tell(one)
		}
	}}
	l.Parts, l.wrong = m.From(ctx, f, m.Folder, slog.New(slog.DiscardHandler))
	l.Files = files
	if l.wrong == nil {
		defer l.Engine.Close()
		l.facts, l.self, l.wrong = l.Meet(ctx)
	}
	l.engine()
	if f != nil {
		l.profiles()
		l.disks(ctx)
	} else {
		l.says(NotLookedAt, "the profiles and the disks", "what they need is in the configuration, which was not taken")
	}
	l.folder()
	l.state(ctx)
	l.former(ctx)
	l.github(ctx)
	l.check(ctx)
	if ctx.Err() != nil {
		tell(Finding{NotLookedAt, "the rest", "this command was stopped before its end"})
	}
	if l.left != nil {
		tell(Finding{Warning, theMachine, fmt.Sprintf("something of it is still there, which the next doctor or a controller that starts removes: %v", l.left)})
	}
}

const (
	theEngine     = "the container engine"
	theDisks      = "the disks"
	theFormer     = "what Runpool 1.x left"
	theController = "the controller that runs"
	theMachine    = "the check of this machine"
)

// look is one look at the machine, with what the parts of it found for those after them.
type look struct {
	controller.Parts
	tell  func(Finding)
	facts engine.Facts // with no name when the engine did not say them
	self  engine.Self
	wrong error // with the engine or with the container of this program

	known
	left error // why something of the check is still on the machine, or nothing
}

func (l *look) says(v Verdict, about, message string, values ...any) {
	l.tell(Finding{v, about, fmt.Sprintf(message, values...)})
}

func (l *look) engine() {
	e := l.facts
	if e.Name == "" {
		l.says(Bad, theEngine, "%v", l.wrong)
		return
	}
	var not []string
	if !e.Supported {
		not = append(not, "the oldest that is supported is "+e.Floor)
	}
	if e.Rootless {
		not = append(not, "its daemon does not run as root")
	}
	if e.Cgroups != 2 {
		not = append(not, fmt.Sprintf("its machine has cgroups %d", e.Cgroups))
	}
	if is := e.Name + " " + e.Version; len(not) > 0 {
		l.says(Warning, theEngine, "%s is not supported: %s. A controller serves with it for as long as its check of the machine passes", is, strings.Join(not, ", and "))
	} else {
		l.says(Good, theEngine, "%s is supported", is)
	}
	if !e.Outlives {
		l.says(Warning, theEngine, `live-restore is off, so a restart of the engine ends the jobs that run: "live-restore": true in its daemon.json has them go on`)
	}
	if l.wrong != nil {
		l.says(Bad, "the container of this program", "%v", l.wrong)
	}
}

// profiles says of each whether its jobs have room here.
func (l *look) profiles() {
	for _, p := range l.File.Profiles {
		about := "the profile " + p.Name
		if l.facts.Name == "" {
			l.says(NotLookedAt, about, "how much this machine has is not known while its engine does not answer")
		} else if why := l.Never(l.facts, p); why != "" {
			l.says(Bad, about, "it can never run on this machine: %s", why)
		} else {
			l.says(Good, about, "this machine has room for a job of it")
		}
	}
}

func (l *look) disks(ctx context.Context) {
	low, err := l.LowDisks(ctx)
	for _, one := range low {
		l.says(Bad, theDisks, "%s", one)
	}
	if err != nil {
		l.says(NotLookedAt, theDisks, "%v", err)
	} else if len(low) == 0 {
		l.says(Good, theDisks, "each has more free than reserve.freeDisk")
	}
}

// former names what carries the labels of version 1, which had no parts. The controller of it that
// still runs uses the same room.
func (l *look) former(ctx context.Context) {
	if l.facts.Name == "" {
		l.says(NotLookedAt, theFormer, "the engine does not answer")
		return
	}
	limited, enough := context.WithTimeoutCause(ctx, answers, fmt.Errorf("the engine did not list it in %s", answers))
	defer enough()
	all, err := l.Engine.Owned(limited, engine.Owner{Instance: engine.AnyInstance})
	left := map[string]int{}
	for _, one := range all {
		if one.Owner.Part == "" {
			left[one.Owner.Instance]++
		}
	}
	for _, instance := range slices.Sorted(maps.Keys(left)) {
		l.says(Warning, theFormer, "the instance %s has %d containers, networks and volumes here. While its controller runs, both give the room of this machine to jobs: "+
			"stop that one, and take it out with the uninstall of 1.x", instance, left[instance])
	}
	if err != nil {
		l.says(NotLookedAt, theFormer, "not all was listed: %v", cmp.Or(context.Cause(limited), err))
	} else if len(left) == 0 {
		l.says(Good, theFormer, "nothing")
	}
}

// check has the machine checked by the code of a controller, or tells what the state says of the one that
// runs: beside it another check would take room that it gives to a job.
func (l *look) check(ctx context.Context) {
	switch {
	case l.runs:
		l.last()
	case l.wrong != nil:
		l.says(NotLookedAt, theMachine, "the engine and the container of this program have to be right first")
	case l.File == nil:
		l.says(NotLookedAt, theMachine, "it stands in the place of a job, and the configuration that says of which one was not taken")
	case len(l.Files) != len(l.File.Profiles):
		l.says(NotLookedAt, theMachine, "it stands in the place of a job, and of no profile whose files are wrong, and those were not read")
	case !slices.Contains(l.facts.Walls, engine.Wall(l.File.Isolation)):
		l.says(Bad, theMachine, "this engine gives no job isolation: %s, since it remaps the users of its containers: take userns-remap out of its daemon.json", l.File.Isolation)
	default:
		l.checks(ctx)
	}
}

func (l *look) checks(ctx context.Context) {
	leave, err := l.Checker(ctx)
	if err != nil {
		l.says(NotLookedAt, theMachine, "%v", err)
		return
	}
	cut := false
	defer func() { l.left = leave(cut) }()
	// The state was read some time ago. A controller that begins from here on makes its own check beside this
	// one, for the minutes that this takes.
	if began, err := l.began(ctx); err != nil {
		l.says(NotLookedAt, theMachine, "it is not made beside a controller, and nobody knows whether one runs: %v", err)
		return
	} else if began {
		l.says(NotLookedAt, theMachine, "a controller began meanwhile, and makes it: ask again once that one takes jobs")
		return
	}
	if l.unread != nil {
		l.says(NotLookedAt, theMachine, "it stands in the place of a job, and the image of that one was not read in the state: %v", l.unread)
		return
	}
	stands, found, err := l.CheckOnce(ctx, l.facts, l.self, l.images)
	cut = err != nil
	for _, one := range found.Failures {
		l.says(Bad, theMachine, "%s: %s", one.Property, one.Text)
	}
	switch {
	case err != nil:
		l.says(NotLookedAt, theMachine, "%v", err)
	case len(found.Failures) == 0:
		l.says(Good, theMachine, "in the place of %s, nothing got out of its networks or over its limits%s", stands, isolation.RestsOn(found.Unheard))
	}
}
