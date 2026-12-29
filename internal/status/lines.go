// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package status

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rhobuild/runpool/v2/internal/terminal"
)

// width is how many columns a line of a page has at most, unless one word needs more.
const width = 80

// minutes is a moment as a person reads it, always in UTC.
const minutes = "2006-01-02 15:04"

// lines is the text of a page. Whatever it is given may hold words that a job wrote, so says alone ends a
// line, and none of them does.
type lines struct{ text strings.Builder }

// says writes a text after what begins its first line. The lines after that one stand a little further in, or a
// job could name itself so that one of them looks like the next line of the page.
func (l *lines) says(begins, text string) {
	line := terminal.Plain(begins)
	indent := strings.Repeat(" ", utf8.RuneCountInString(line)+2)
	between := ""
	for word := range strings.FieldsSeq(terminal.Plain(text)) {
		if between != "" && utf8.RuneCountInString(line+between+word) > width {
			fmt.Fprintln(&l.text, line)
			line, between = indent, ""
		}
		line, between = line+between+word, " "
	}
	fmt.Fprintln(&l.text, line)
}

func (l *lines) title(text string) {
	l.says("", "")
	l.says("", text)
}

func (l *lines) titleOf(what string, many int) {
	if many == 0 {
		l.title(what + ": none")
	} else {
		l.title(fmt.Sprintf("%s: %d", what, many))
	}
}

// entry writes what is known of one thing beside its name.
func (l *lines) entry(name, text string) { l.says(fmt.Sprintf("  %-10s  ", name), text) }

// at gives a moment, and how far it is from now.
func (p *page) at(t time.Time) string {
	return t.UTC().Format(minutes+" UTC") + " (" + p.ago(t) + ")"
}

func (p *page) ago(t time.Time) string {
	if d := p.now.Sub(t); d >= 0 {
		return long(d) + " ago"
	}
	return "in " + long(t.Sub(p.now))
}

// long writes a time by the largest unit of which it has two, and nothing smaller.
func long(d time.Duration) string {
	switch {
	case d < 2*time.Minute:
		return count(int(d/time.Second), "second")
	case d < 2*time.Hour:
		return count(int(d/time.Minute), "minute")
	case d < 48*time.Hour:
		return count(int(d/time.Hour), "hour")
	}
	return count(int(d/(24*time.Hour)), "day")
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
