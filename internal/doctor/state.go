// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package doctor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/controller/imagebook"
	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

const theState = "the state"

// folder says where the machine has the state. A controller takes the disk of that folder for the one
// of the volumes in which the jobs write.
func (l *look) folder() {
	if l.self.Container == "" {
		return // That it was not found is told, and nothing is known of its folders.
	}
	at, below := l.Folder, ""
	for ; l.self.Folders[at] == "" && at != "/"; at = path.Dir(at) {
		below = path.Join(path.Base(at), below)
	}
	on := path.Join(l.self.Folders[at], below)
	switch {
	case l.self.Folders[at] == "":
		l.says(Warning, theState, "the folder %s is in this container alone. Mount a volume there, or the state goes with the container, "+
			"and the next one knows nothing of the scale sets and the jobs that it made", l.Folder)
	case !strings.HasPrefix(on, l.facts.Folder+"/"):
		l.says(Warning, theDisks, "the state is in %s of this machine, and the engine keeps the volumes of the jobs in %s. When those are two disks nobody sees "+
			"the second one get full: have the state in a volume of the engine", on, l.facts.Folder)
	}
}

// known is what the state says, and what the system says of its folder.
type known struct {
	closed  error             // why no controller could write there, or nothing
	damaged error             // what is wrong with it, or nothing
	runs    bool              // a program has the name of its instance, and
	seen    controller.Seen   // this is what its controller wrote, or with none
	images  []runnerimage.Row // these are those of the next one, or
	unread  error             // why the one of these two was not read
	sets    []scalesets.Row   // that it has, or
	untold  error             // why nobody knows them
}

// state tells how the state is, and finds whether its controller runs.
func (l *look) state(ctx context.Context) {
	store, err := fromDisk(ctx, l.Read)
	none, waits := errors.Is(err, state.ErrNoState), errors.Is(err, state.ErrOlder) || errors.Is(err, state.ErrCut)
	switch {
	case errors.Is(err, errSilent):
		l.says(NotLookedAt, theState, "%v for %s, and a controller could not open the state either", err, l.Folder)
	case err != nil && !none && !waits:
		l.says(Bad, theState, "%v", err)
	default:
		// To read all of a large one takes its time, which has no limit but a stop.
		l.known, _ = controller.Within(ctx, func(ctx context.Context) (known, error) { return l.reads(ctx, store), nil }) //nolint:errcheck // a stop is told at the end
		switch {
		case l.closed != nil:
			l.says(Bad, theState, "no controller could have it: %v", l.closed)
		case none:
			l.says(Good, theState, "there is none yet in %s, and a controller makes it at its first start", l.Folder)
		case waits:
			l.says(Warning, theState, "%v", err)
		case l.damaged != nil:
			l.says(Bad, theState, "%v", l.damaged)
		default:
			l.says(Good, theState, "it is that of the instance %s, and is not damaged", store.Instance())
		}
	}
	if err != nil && !none {
		l.untold = err
	}
}

// reads gives what is known of a store that is open, or of a folder that gives none. Whether a controller runs
// is asked again before the check, and when nobody knows it then, that says why.
func (l *look) reads(ctx context.Context, store *state.Store) (is known) {
	if is.closed = state.Writable(l.Folder); store == nil {
		return is
	}
	defer store.Close()
	is.damaged = cmp.Or(controller.Named(store.Instance()), store.Intact(ctx))
	if is.untold = is.damaged; is.untold == nil {
		is.sets, is.untold = controller.SetBook{Store: store}.ScaleSets(ctx)
	}
	if is.runs, _ = controller.Running(l.Proc, store.Instance()); is.runs { //nolint:errcheck // as above
		is.unread = store.View(ctx, func(v *state.View) (err error) { is.seen, err = controller.See(v); return err })
	} else {
		is.images, is.unread = imagebook.Book{Store: store}.Images(ctx)
	}
	return is
}

// began says whether a controller runs by now, also one that has only made the state of the folder.
func (l *look) began(ctx context.Context) (bool, error) {
	store, err := fromDisk(ctx, l.Read)
	if errors.Is(err, state.ErrNoState) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer store.Close()
	return controller.Running(l.Proc, store.Instance())
}

// last tells what the state says of the controller that runs, and of the last check there.
func (l *look) last() {
	if l.unread != nil {
		l.says(NotLookedAt, theMachine, "the controller that runs makes it, and what the state says of that one was not read: %v", l.unread)
		return
	}
	needs, checked, why := l.seen.Whole()
	for _, one := range needs {
		about := theController
		if one.About != "" {
			about = "the loop " + one.About + " of " + theController
		}
		l.says(Bad, about, "%s", one.Message)
	}
	h, last := l.seen.Host, "None has ended yet"
	if at := h.IsolationCheckedAt.UTC().Format("2006-01-02 15:04 MST"); len(h.IsolationFailures) > 0 {
		last = "The last one failed, at " + at + ": " + strings.Join(h.IsolationFailures, ", ")
	} else if !h.IsolationCheckedAt.IsZero() {
		last = "The last one passed, at " + at + unheard(h.IsolationUnheard)
	}
	switch {
	case !checked:
		if why != "" {
			why = " (" + why + ")"
		}
		l.says(NotLookedAt, theMachine, "the controller that runs makes it before its first job, and the state does not say that it has%s. %s", why, last)
	case len(h.IsolationFailures) > 0:
		l.says(Bad, theMachine, "the controller that runs made it. %s", last)
	default:
		l.says(Good, theMachine, "the controller that runs made it. %s", last)
	}
}

// unheard says on what a check rests that heard nothing by some ways, or nothing.
func unheard(ways []string) string {
	if len(ways) == 0 {
		return ""
	}
	return fmt.Sprintf(". It rests on the form of the networks alone for %s, by which this machine hears no container, as when its own firewall drops what they send",
		strings.Join(ways, ", "))
}
