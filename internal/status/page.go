// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package status

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// WritePage writes the document for a person, and what needs one first. Its words and its form may change
// at any time, so a program reads what WriteJSON writes.
func (d Document) WritePage(to io.Writer, now time.Time) error {
	p := &page{Document: d, now: now}
	p.attention()
	p.controller()
	if d.Host != nil {
		p.machine()
		p.addresses()
		p.runners()
		p.images()
		p.jobs()
	}
	_, err := io.WriteString(to, p.text.String())
	return err
}

// page is a document that is written for a person at a moment.
type page struct {
	Document
	lines
	now time.Time
}

func (p *page) attention() {
	if len(p.Attention) == 0 {
		p.says("", "Nothing needs a person.")
		return
	}
	p.says("", fmt.Sprintf("What needs a person: %d", len(p.Attention)))
	for _, one := range p.Attention {
		what := one.Code
		if one.About != nil {
			what += ": " + *one.About
		}
		p.says("", "")
		p.says("  ", what)
		p.says("    ", one.Message)
		if one.Since != nil {
			p.says("    ", "Since "+p.at(*one.Since))
		}
		if does := controller.ToDo(one.Code); does != "" {
			p.says("    ", "To do: "+does)
		}
	}
}

func (p *page) controller() {
	p.title("Controller: " + strings.ReplaceAll(string(p.Controller), "_", " "))
	if p.Instance != nil {
		p.entry("Instance", *p.Instance)
	}
	p.entry("Version", p.Version+", that of this command")
	if p.Host != nil {
		p.alive()
		p.entry("New jobs", p.admission(p.Host.Admission))
	}
	switch {
	case !p.Config.Valid:
		p.entry("Config", p.Config.Path+" is refused, as told above")
	case p.Host == nil:
		p.entry("Config", p.Config.Path)
	default:
		p.entry("Config", p.Config.Path+". The reserve, the room and the profiles below are by this file as it is now. A controller goes by what it read when it started.")
	}
	for _, one := range p.Config.Warnings {
		p.entry("", "Warning: "+one)
	}
}

// alive tells when the controller last gave a sign of life, since all that the page has is of then.
func (p *page) alive() {
	var last time.Time
	for _, one := range p.Loops {
		if one.LastHeartbeatAt != nil && one.LastHeartbeatAt.After(last) {
			last = *one.LastHeartbeatAt
		}
	}
	switch {
	case last.IsZero():
		p.entry("Seen alive", "not yet")
	case p.Controller == Running:
		p.entry("Seen alive", p.ago(last))
	default:
		p.entry("Seen alive", p.at(last)+". What follows is as it was then.")
	}
}

// admission says whether new jobs begin, after those two words.
func (p *page) admission(a Admission) string {
	switch {
	case p.Controller != Running:
		return "do not begin while no controller runs. Those that run go on."
	case a.State == state.AdmissionOpen && a.ChangedAt != nil:
		return "begin here since " + p.at(*a.ChangedAt)
	case a.Code != nil && a.Message != nil && a.ChangedAt != nil:
		return "do not begin here: " + p.wrong(state.ErrorInfo{Code: *a.Code, Message: *a.Message, Since: *a.ChangedAt})
	}
	return "do not begin yet: Runpool has not judged this machine"
}

// wrong says what is wrong with something, but for a message that the page has told already.
func (p *page) wrong(is state.ErrorInfo) string {
	message := strings.ReplaceAll(is.Message, "\n", "; ")
	if slices.ContainsFunc(p.Attention, func(a Attention) bool { return a.Code == is.Code && strings.Contains(a.Message, message) }) {
		message = "as told above"
	}
	return is.Code + " since " + p.at(is.Since) + ": " + message
}
