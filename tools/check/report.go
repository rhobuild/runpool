// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// annotations is how many errors GitHub shows for one step. It drops the
	// rest and does not say so.
	annotations = 10
	// lines is how many of the last ones an error quotes of a program.
	lines = 60
)

// report tells each verdict as it comes, and the whole at the end.
type report struct {
	mu     sync.Mutex
	out    io.Writer
	start  time.Time
	github bool
	limit  time.Duration // of the call
	code   code
	read   int               // what all the checks read together
	by     map[code][]string // the checks that ended with each code
	told   map[string]string // the check that told what a compiler says of a place
	waits  bool              // a part is left to another call
	notes  []string          // the annotations, which go last
	more   int               // the problems that have none
}

func newReport(out io.Writer, github bool, limit time.Duration) *report {
	return &report{out: out, start: time.Now(), github: github, limit: limit, by: map[code][]string{}, told: map[string]string{}}
}

func (r *report) add(name string, v verdict, took time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := v.code()
	r.read += v.read
	r.code = worst(r.code, c)
	r.by[c] = append(r.by[c], name)
	word := map[code]string{holds: "ok", broken: "FAIL", stopped: "STOP", partial: "PART"}[c]
	if c == holds && v.read == 0 {
		word = "LEFT"
	}
	r.line("%-4s  %-15s %d %s, %.1f s", word, name, v.read, v.unit, took.Seconds())
	for _, p := range v.problems {
		r.problem(name, p)
	}
	if v.err != nil {
		r.line("      it could not judge: %s", strings.ReplaceAll(v.err.Error(), "\n", "\n      | "))
	}
	for _, left := range v.left {
		r.line("      not judged: %s", left)
	}
	if v.read == 0 && c == partial {
		r.line("      it found nothing to judge")
	}
	r.waits = r.waits || len(v.waits) > 0
	for _, waits := range v.waits {
		r.line("      left to another call: %s", waits)
	}
}

func (r *report) problem(name string, p problem) {
	place := p.path
	if p.line > 0 {
		place = fmt.Sprintf("%s:%d", p.path, p.line)
	}
	if p.compile {
		if by := r.told[place]; by != "" && by != name {
			r.line("      %s: what %s told", place, by)
			return
		}
		r.told[place] = name
	}
	r.line("      %s: %s", place, p.what)
	for _, line := range p.detail { // all of it: a test that hung may do it once, and nothing else keeps this
		r.said(line)
	}
	if len(r.notes) == annotations {
		r.more++
		return
	}
	r.notes = append(r.notes, annotation(name, p))
}

// close says how the call ended, in one line that is always the last.
func (r *report) close() code {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.github {
		if r.more > 0 {
			r.notes[annotations-1] = fmt.Sprintf("::error title=check::%d problems more, in the log of this step", r.more+1)
		}
		for _, note := range r.notes {
			r.line("%s", note)
		}
	}
	ended, what := r.ended()
	if took := time.Since(r.start); took > r.limit/2 { // a sign, which fails nothing
		late := fmt.Sprintf("it took %s, more than half of the %s that a call has", took.Round(time.Second), r.limit)
		if r.github {
			r.line("::warning title=check::%s", late)
		}
		what += "; " + late
	}
	r.line("check: %d, %s", ended, what)
	return ended
}

// ended is the code of the call, and what it means here.
func (r *report) ended() (ended code, what string) {
	switch {
	case r.code == holds && r.read == 0:
		return partial, "all that it asked for is left to another call"
	case r.code == holds && r.waits:
		return holds, "the tree holds, but for what is left to another call"
	case r.code == holds:
		return holds, "the tree holds"
	}
	var why []string
	for _, one := range []struct {
		code code
		what string
	}{{broken, "it does not hold"}, {stopped, "it could not judge"}, {partial, "it judged nothing or a part"}} {
		if names := r.by[one.code]; len(names) > 0 {
			slices.Sort(names)
			why = append(why, one.what+": "+strings.Join(names, ", "))
		}
	}
	return r.code, strings.Join(why, "; ")
}

// tell gives a line of a suite before its verdict is there.
func (r *report) tell(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.said(line)
}

// said is a line of a program. The bar keeps GitHub from reading an order in it.
func (r *report) said(line string) { r.line("      | %s", line) }

func (r *report) line(format string, args ...any) {
	_, _ = fmt.Fprintf(r.out, format+"\n", args...) // the code says how it ended too
}

// annotation is the order by which GitHub shows a problem on its line.
func annotation(name string, p problem) string {
	property := strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C")
	text := strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
	return fmt.Sprintf("::error file=%s,line=%d,title=%s::%s",
		property.Replace(p.path), max(p.line, 1), property.Replace(name), text.Replace(p.what))
}
