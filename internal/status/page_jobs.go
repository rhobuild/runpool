// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package status

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// address is where jobs come from: a repository, an organization or an enterprise, and a runner group there.
type address struct{ url, group string }

func addressOf(url string, group *string) address {
	if group == nil {
		return address{url: url}
	}
	return address{url, *group}
}

func (p *page) addresses() {
	var all []address
	add := func(one address) {
		if !slices.Contains(all, one) {
			all = append(all, one)
		}
	}
	for _, one := range p.ScaleSets {
		add(addressOf(one.URL, one.RunnerGroup))
	}
	for _, one := range p.UnservedTargets {
		add(addressOf(one.URL, one.RunnerGroup))
	}
	p.titleOf("Addresses", len(all))
	for _, at := range all {
		if at.group == "" {
			p.says("  ", at.url)
		} else {
			p.says("  ", at.url+", runner group "+at.group)
		}
		for _, one := range p.ScaleSets {
			if addressOf(one.URL, one.RunnerGroup) == at {
				p.scaleSet(one)
			}
		}
		for _, one := range p.UnservedTargets {
			if addressOf(one.URL, one.RunnerGroup) == at {
				p.says("    ", "no profile serves it yet")
				p.says("      ", p.wrong(one.Error))
			}
		}
	}
}

func (p *page) scaleSet(s ScaleSet) {
	jobs, room := "jobs from GitHub not known", "room for more not known"
	if s.AssignedJobs != nil {
		jobs = count(*s.AssignedJobs, "job") + " from GitHub"
	}
	switch {
	case s.FitsNow == nil:
	case *s.FitsNow == 0:
		room = "no room for more"
	default:
		room = fmt.Sprintf("room for %d more", *s.FitsNow)
	}
	is := ""
	switch s.State {
	case state.ScaleSetServing, state.ScaleSetRetired:
	case state.ScaleSetCreating:
		is = ". GitHub is asked to make its scale set"
	case state.ScaleSetFailed:
		is = ". It takes no jobs"
	case state.ScaleSetRetiring:
		is = ". It is being taken out"
	}
	p.says("    ", fmt.Sprintf("%s: %s, %s here, %s%s", s.Profile, jobs, count(s.Runners, "runner"), room, is))
	if s.Error != nil {
		p.says("      ", p.wrong(*s.Error))
	}
	var asked, not []string
	for _, l := range s.Labels {
		if l.LastRequestedAt == nil {
			not = append(not, l.Name)
		} else {
			asked = append(asked, l.Name+" "+p.ago(*l.LastRequestedAt))
		}
	}
	if len(asked) > 0 {
		p.says("      ", "last asked for: "+strings.Join(asked, ", "))
	}
	if len(not) > 0 {
		p.says("      ", "no job was seen to ask for: "+strings.Join(not, ", "))
	}
}

func (p *page) runners() {
	p.titleOf("Runners", len(p.Runners))
	for _, r := range p.Runners {
		p.says("  ", r.Name)
		p.says("    ", p.does(r))
		switch {
		case r.Purpose == state.ForProbe:
			p.says("    ", "tries for Runpool whether jobs work here, and takes none")
		case r.Job == nil && r.FirstBusyAt == nil:
			p.says("    ", "profile "+r.Profile)
		default:
			p.says("    ", named(r.Job))
			p.says("    ", p.got(r))
		}
	}
}

// does says how far a runner is.
func (p *page) does(r Runner) string {
	created := " since " + p.at(r.CreatedAt)
	switch r.State {
	case state.RunnerCreating, state.RunnerProvisioned:
		return "is being made" + created
	case state.RunnerRegistered:
		if r.FirstBusyAt != nil {
			return "has a job since " + p.at(*r.FirstBusyAt)
		}
		if r.Job != nil {
			return "is given a job"
		}
		return "waits for a job" + created
	case state.RunnerFinished:
		return "is over, and not removed from this machine yet"
	case state.RunnerRemoved:
		return "is gone from this machine, and GitHub may still have it"
	}
	return string(r.State)
}

func (p *page) images() {
	p.titleOf("Images", len(p.RunnerImages))
	for _, one := range p.RunnerImages {
		name, _, _ := strings.Cut(one.Reference, "@") // Its digest comes after it.
		p.says("  ", fmt.Sprintf("%s (%.19s)", name, one.Digest))
		is := ""
		switch one.State {
		case state.ImageCandidate:
			is = "no job begins in it yet. It is pulled and checked first, and waits for its turn after that"
		case state.ImageCurrent:
			is = "it is the one for new jobs"
			if e := one.Error; e != nil && !controller.Offers(state.Image{State: one.State, ErrorInfo: *e}) {
				is += ", and none begins in it for as long as this is wrong: " + e.Code
			}
		case state.ImagePrevious:
			is = "it is the one to go back to, until the one for new jobs has finished a job. New jobs begin in it only while this machine does not have that one, or could not check it"
		case state.ImageFailed:
			is = "no job begins in it, since it failed"
		case state.ImageRetiring:
			is = "no job begins in it any more"
		}
		p.says("    ", is)
		if len(one.Profiles) > 0 {
			p.says("    ", "of the profiles "+strings.Join(one.Profiles, ", "))
		}
		p.says("    ", p.eol(one))
		if one.Error != nil {
			p.says("    ", p.wrong(*one.Error))
		}
	}
}

// eol says until when GitHub gives jobs to the runner in an image.
func (p *page) eol(one RunnerImage) string {
	if one.RunnerVersion == nil {
		return "the version of its runner is not known yet"
	}
	runner := "its runner " + *one.RunnerVersion
	if one.RunnerEOLAt == nil {
		if one.RunnerEOLSource == nil {
			return "until when GitHub gives jobs to " + runner + " is not known yet"
		}
		return "GitHub gives jobs to " + runner + ", and names no end of that yet"
	}
	end := one.RunnerEOLAt.UTC().Format(time.DateOnly) + " (" + p.ago(*one.RunnerEOLAt) + ")"
	if one.RunnerEOLSource != nil && *one.RunnerEOLSource == state.EOLFromRunpool {
		end += ", as Runpool reckons since GitHub does not say"
	}
	if !p.now.Before(*one.RunnerEOLAt) {
		return "GitHub gives no jobs to " + runner + " since " + end
	}
	return "GitHub gives jobs to " + runner + " until " + end
}

func (p *page) jobs() {
	last := p.History.Last
	if len(last) == 0 {
		p.titleOf("Last jobs", 0)
		return
	}
	p.title(fmt.Sprintf("Last jobs: %d of %d, the newest first, with their end in UTC", len(last), p.History.Total))
	for _, r := range last {
		end, result := "not known", "not known"
		if r.FinishedAt != nil {
			end = r.FinishedAt.UTC().Format(minutes)
		}
		if r.Job != nil && r.Job.Result != nil {
			result = *r.Job.Result
		}
		begins := fmt.Sprintf("  %-*s  ", len(minutes), end)
		p.says(fmt.Sprintf("%s%-9s  ", begins, result), named(r.Job))
		p.says(strings.Repeat(" ", len(begins)), p.got(r))
	}
}

func named(j *Job) string {
	if j == nil {
		return "a job that GitHub has not named"
	}
	return fmt.Sprintf("%s: %s (run %d)", j.Repository, cmp.Or(j.Name, "with no name"), j.RunID)
}

// got says what a job asked for, which profile it got, for how long, and whether Runpool ended it.
func (p *page) got(r Runner) string {
	text := "got "
	if r.Job != nil {
		text = "asked for [" + strings.Join(r.Job.Labels, ", ") + "], got "
	}
	if text += r.Profile; r.FirstBusyAt != nil && r.FinishedAt != nil {
		text += " for " + long(r.FinishedAt.Sub(*r.FirstBusyAt))
	}
	if r.StopReason != nil {
		text += ". Runpool stopped its runner: " + *r.StopReason
	}
	return text
}
