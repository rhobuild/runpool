// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package uninstall

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// Write shows it to a person, each thing once, and says what was not read. A kind that has none is
// left out.
func (i Inventory) Write(to io.Writer) error {
	t := tabwriter.NewWriter(to, 0, 0, 2, ' ', 0)
	fmt.Fprintf(t, "The instance %s has its state", i.Instance)
	if len(i.Runners)+len(i.Sets)+len(i.Volumes)+len(i.Images)+len(i.Objects) == 0 {
		fmt.Fprintln(t, ", and nothing else was found.")
	} else {
		fmt.Fprintln(t, " and all this:")
	}
	section(t, "Runners, as `runpool serve` last wrote them down", i.Runners, runner)
	section(t, "Scale sets at GitHub", i.Sets, func(r scalesets.Row) string {
		return fmt.Sprintf("%s\t%s\t%s", r.Name, r.Target.URL, r.State)
	})
	section(t, "Cache volumes", i.Volumes, volume)
	section(t, "Images", i.Images, image)
	section(t, "Containers, networks and other volumes", slices.DeleteFunc(slices.Clone(i.Objects), i.lists), func(o engine.Object) string {
		line := fmt.Sprintf("%s\t%s", o.Kind, o.Name)
		switch {
		case o.Owner.Part == "":
			line += "\tstays, since only its label is of this instance"
		case o.Owner.Runner != "":
			line += "\tof the runner " + o.Owner.Runner
		}
		return line
	})
	if err := errors.Join(i.Unread...); err != nil {
		section(t, "Not read, so there may be more", strings.Split(err.Error(), "\n"), func(line string) string { return line })
	}
	if i.Damaged() {
		fmt.Fprintf(t, "  A scale set that the state has lost is not shown. At GitHub its name has %s in it.\n"+
			"  Nor is an image that it has lost. It stays on this machine, where `docker image ls` lists it among the others.\n", i.Instance)
	}
	return t.Flush()
}

// Damaged says whether the state is, so that it may have lost some of what it had.
func (i Inventory) Damaged() bool { return errors.Is(errors.Join(i.Unread...), state.ErrDamaged) }

// section writes what there is of one kind, a line for each.
func section[T any](to io.Writer, title string, all []T, line func(T) string) {
	if len(all) > 0 {
		fmt.Fprintf(to, "\n%s: %d\n", title, len(all))
	}
	for _, one := range all {
		fmt.Fprintf(to, "  %s\n", line(one))
	}
}

// lists says whether an object of the engine is a cache volume that the state has too.
func (i Inventory) lists(o engine.Object) bool {
	return o.Kind == engine.KindVolume && slices.ContainsFunc(i.Volumes, func(v state.Volume) bool { return v.Name == o.Name })
}

func runner(r state.Runner) string {
	line := fmt.Sprintf("%s\t%s", r.Name, r.State)
	switch {
	case !r.FirstBusyAt.IsZero() && r.FinishedAt.IsZero():
		line += "\thas a job since " + r.FirstBusyAt.UTC().Format("2006-01-02 15:04 UTC")
		if r.Job.Repository != "" { // GitHub tells it after the capsule does, or never.
			line += fmt.Sprintf(", of %s in the run %d", r.Job.Repository, r.Job.RunID)
		}
	case !r.RemovedAt.IsZero() && r.AbsentAtGitHubSince.IsZero():
		line += "\tGitHub may still have it"
	}
	return line
}

func volume(v state.Volume) string {
	size := "not measured yet"
	if !v.MeasuredAt.IsZero() {
		size = fmt.Sprintf("%.1f GiB", float64(v.SizeBytes)/(1<<30))
	}
	return fmt.Sprintf("%s\t%s\t%s", v.Name, v.Target.URL, size)
}

func image(one state.Image) string {
	line := fmt.Sprintf("%s\t%s", one.Reference, one.Digest)
	if one.Preexisting {
		line += "\tstays, since the machine had it before"
	}
	return line
}
