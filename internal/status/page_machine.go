// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package status

import (
	"fmt"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/config/scalar"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/isolation"
	"github.com/rhobuild/runpool/v2/internal/state"
)

func (p *page) machine() {
	p.title("This machine")
	h := p.Host
	switch e := h.Engine; {
	case e == nil:
		p.entry("Engine", "not known: no controller has seen it yet")
	case e.Supported:
		p.entry("Engine", e.Name+" "+e.Version+", supported")
	default:
		p.entry("Engine", fmt.Sprintf("%s %s, not supported: the oldest version that is supported is %s", e.Name, e.Version, e.Floor))
	}
	p.isolation(h)
	p.amount("Processors", h.NanoCPUs, func(n int64) string { return scalar.Processors(n).String() })
	p.amount("Memory", h.MemoryBytes, controller.Size)
	p.amount("Swap", h.SwapBytes, controller.Size)
	for _, one := range h.Disks.FileSystems {
		p.entry("Disk", fmt.Sprintf("%s free where the %s are", controller.Size(one.FreeBytes), strings.Join(one.Holds, " and the ")))
	}
	if h.Disks.MeasuredAt == nil {
		p.entry("Disks", "not measured yet")
	} else {
		p.entry("", "measured "+p.ago(*h.Disks.MeasuredAt))
	}
	if e := h.Disks.Error; e != nil {
		p.entry("", "Since "+p.at(e.Since)+" they cannot be measured: "+e.Message)
	}
}

// isolation says what keeps a job in, and never that it was proved: a check tries some ways out, and not
// each that there is. While no job may begin, the last check may be of a controller before, with another
// engine than that of now.
func (p *page) isolation(h *Host) {
	i := h.Isolation
	if i == nil {
		p.entry("Isolation", "not checked yet, and no job begins before that")
		return
	}
	if i.Mode == string(config.None) {
		p.entry("Isolation", i.Mode+": a job is as strong as root on this machine")
	} else {
		p.entry("Isolation", i.Mode)
	}
	checked := p.at(i.CheckedAt)
	if h.Admission.State == state.AdmissionOpen && h.Engine != nil {
		checked += " with " + h.Engine.Name + " " + h.Engine.Version
	}
	if len(i.Failures) > 0 {
		p.entry("Checked", checked+", and these do not hold: "+strings.Join(i.Failures, ", "))
	} else {
		p.entry("Checked", checked+": nothing got out of its networks or over its limits"+isolation.RestsOn(i.Unheard))
	}
}

// amount says how much of something is free for more jobs, in its own unit.
func (p *page) amount(name string, a Amount, write func(int64) string) {
	taken := "none for the runners here"
	if a.Used > 0 {
		taken = write(a.Used) + " for the runners here"
	}
	switch {
	case a.Total == nil:
		p.entry(name, "not known, with "+taken)
	case *a.Total == 0:
		p.entry(name, "none")
	case a.Reserved == nil:
		p.entry(name, fmt.Sprintf("%s in all, with %s and a reserve that is not known", write(*a.Total), taken))
	default:
		p.entry(name, fmt.Sprintf("%s free of %s, with %s and %s in reserve", write(max(0, *a.Total-*a.Reserved-a.Used)), write(*a.Total), taken, write(*a.Reserved)))
	}
}
