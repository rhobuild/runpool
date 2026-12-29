// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package status

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/migration"
	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// Known is all that a document is made of.
type Known struct {
	Version string
	Config  controller.Configured
	// Attention is all that needs a person, in the state and in the configuration.
	Attention []controller.Attention

	// Seen is nil when no controller ever began, and nothing below it is known then.
	Seen     *controller.Seen
	Instance string
	Running  bool
	Volumes  []state.Volume
	History  []state.Runner // the newest first
	Total    int            // of the whole history
	// Floor is the oldest version of the engine that is supported, and Supported says it of this one.
	Floor     string
	Supported bool
}

// Of gives the document of what is known now.
func Of(k Known, now time.Time) Document {
	d := Document{SchemaVersion: Version, Version: k.Version, TakenAt: now.UTC(), Controller: NeverStarted, Config: configOf(k.Config),
		Attention: each(k.Attention, func(one controller.Attention) Attention {
			return Attention{one.Code, known(one.About), one.Message, moment(one.Since)}
		}),
		RunnerImages: []RunnerImage{}, ScaleSets: []ScaleSet{}, UnservedTargets: []UnservedTarget{},
		Runners: []Runner{}, History: History{Last: []Runner{}}, CacheVolumes: []CacheVolume{}, Loops: []Loop{}}
	if k.Seen == nil {
		return d
	}
	d.Instance, d.Controller = &k.Instance, Stopped
	if k.Running {
		d.Controller = Running
	}
	d.Host = k.host()
	d.RunnerImages = each(k.Seen.Images, k.image)
	d.ScaleSets = each(slices.DeleteFunc(slices.Clone(k.Seen.Sets), func(one state.ScaleSet) bool { return one.State == state.ScaleSetRetired }), k.scaleSet)
	d.UnservedTargets = each(k.Seen.Host.UnservedTargets, func(one state.UnservedTarget) UnservedTarget {
		return UnservedTarget{one.URL, known(one.RunnerGroup), one.ErrorInfo}
	})
	d.Runners = each(k.Seen.Runners, k.runner)
	d.History = History{k.Total, each(k.History, k.runner)}
	d.CacheVolumes = each(k.Volumes, k.volume)
	d.Loops = each(k.Seen.Loops, func(one state.Loop) Loop {
		return Loop{one.Name, moment(one.LastHeartbeatAt), failure(one.Error, one.ErrorSince)}
	})
	return d
}

// each makes a list of another, and never none.
func each[From, To any](all []From, of func(From) To) []To {
	made := make([]To, len(all))
	for i, one := range all {
		made[i] = of(one)
	}
	return made
}

// known gives what is not zero. It is for what the state has as zero while nobody knows it.
func known[T comparable](one T) *T {
	if one == *new(T) {
		return nil
	}
	return &one
}

func moment(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func failure(message string, since time.Time) *Failure {
	if message == "" {
		return nil
	}
	return &Failure{message, since}
}

func configOf(c controller.Configured) Config {
	d := Config{Path: c.Path, Valid: c.Refused == nil, Errors: []string{}, Warnings: []string{}}
	if required, is := errors.AsType[*migration.RequiredError](c.Refused); is {
		d.Errors = append(d.Errors, required.Error())
	}
	if wrong, is := errors.AsType[document.Problems](c.Refused); is {
		d.Errors = append(d.Errors, strings.Split(wrong.Error(), "\n")...)
	}
	if c.File != nil {
		d.Warnings = each(c.File.Warnings, document.Problem.String)
	}
	return d
}

func (k Known) host() *Host {
	h, taken := k.Seen.Host, k.Seen.Taken()
	reserved, says := k.Config.Reserved()
	amount := func(total, reserved, used int64) Amount {
		a := Amount{Used: used}
		if h.Engine.Name != "" {
			a.Total = &total
		}
		if says {
			a.Reserved = &reserved
		}
		return a
	}
	d := &Host{
		NanoCPUs:    amount(h.Engine.Capacity.NanoCPUs, reserved.NanoCPUs, taken.NanoCPUs),
		MemoryBytes: amount(h.Engine.Capacity.MemoryBytes, reserved.MemoryBytes, taken.MemoryBytes),
		SwapBytes:   amount(h.Engine.Capacity.SwapBytes, reserved.SwapBytes, taken.SwapBytes),
		Disks:       Disks{moment(h.DisksMeasuredAt), failure(h.DisksError, h.DisksErrorSince), each(h.Disks, func(one state.Disk) state.Disk { return one })},
		Admission:   Admission{h.Admission.State, known(h.Admission.Code), known(h.Admission.Message), moment(h.Admission.ChangedAt)},
	}
	if h.Engine.SwapError != "" {
		d.SwapBytes.Total = nil
	}
	if e := h.Engine; e.Name != "" {
		d.Engine = &Engine{Name: e.Name, Version: e.Version, Supported: k.Supported, Floor: k.Floor, LiveRestore: e.LiveRestore}
	}
	if !h.IsolationCheckedAt.IsZero() {
		d.Isolation = &Isolation{h.CheckedIsolationMode, h.IsolationCheckedAt, texts(h.IsolationFailures), texts(h.IsolationUnheard)}
	}
	return d
}

func texts(all []string) []string { return append([]string{}, all...) }

func (k Known) image(one state.Image) RunnerImage {
	d := RunnerImage{Reference: one.Reference, Digest: one.Digest, Profiles: []string{}, State: one.State, Error: errorOf(one.ErrorInfo),
		RunnerVersion: known(one.RunnerVersion), RunnerEOLAt: moment(one.RunnerEOLAt), RunnerEOLSource: known(one.RunnerEOLSource)}
	if k.Config.File != nil {
		for _, p := range k.Config.File.Profiles {
			if runnerimage.ReferenceOf(p.Image, controller.RunnerImage) == one.Reference {
				d.Profiles = append(d.Profiles, p.Name)
			}
		}
	}
	return d
}

func errorOf(one state.ErrorInfo) *state.ErrorInfo {
	if one.Code == "" {
		return nil
	}
	return &one
}

func (k Known) scaleSet(one state.ScaleSet) ScaleSet {
	d := ScaleSet{ID: one.ID, GitHubID: known(one.GitHubID), Name: one.Name, URL: one.Target.URL, RunnerGroup: known(one.RunnerGroup.Name),
		Profile: one.Profile, State: one.State, Error: errorOf(one.ErrorInfo), LastContactAt: moment(one.LastContactAt),
		Labels: each(one.Labels, func(l state.Label) Label { return Label{l.Name, moment(l.LastRequestedAt)} })}
	if !one.AssignedJobsCountedAt.IsZero() {
		d.AssignedJobs = &one.AssignedJobs
	}
	if n, is := k.Config.FitNow(one.Profile, *k.Seen); is {
		d.FitsNow = &n
	}
	for _, r := range k.Seen.Runners {
		if r.ScaleSetID == one.ID && r.State != state.RunnerRemoved {
			d.Runners++
		}
	}
	return d
}

// runner gives one with the address of its scale set, which may be retired and then stands in no list.
func (k Known) runner(one state.Runner) Runner {
	d := Runner{Name: one.Name, Purpose: one.Purpose, ScaleSetID: known(one.ScaleSetID), Profile: one.Profile, State: one.State,
		CreatedAt: one.CreatedAt, FirstBusyAt: moment(one.FirstBusyAt), FinishedAt: moment(one.FinishedAt), ExitCode: one.ExitCode, StopReason: known(one.StopReason)}
	if i := slices.IndexFunc(k.Seen.Sets, func(s state.ScaleSet) bool { return s.ID == one.ScaleSetID }); i >= 0 {
		d.URL = &k.Seen.Sets[i].Target.URL
	}
	if j := one.Job; j.RunID != 0 {
		d.Job = &Job{j.Repository, j.Name, j.RunID, texts(j.Labels), known(j.Result)}
	}
	return d
}

func (k Known) volume(one state.Volume) CacheVolume {
	d := CacheVolume{Name: one.Name, URL: one.Target.URL, LastUsedAt: one.LastUsedAt, Retiring: one.Retiring}
	if i := slices.IndexFunc(k.Seen.Runners, func(r state.Runner) bool { return r.ID == one.RunnerID }); i >= 0 {
		d.Runner = &k.Seen.Runners[i].Name
	}
	return d
}
