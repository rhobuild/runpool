// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package main

import (
	"io"
	"os"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
)

// at sends a signal each time that it reads some words.
type at struct {
	signals chan<- os.Signal
	send    map[string]os.Signal
	read    strings.Builder
}

func (a *at) Write(text []byte) (int, error) {
	for words, signal := range a.send {
		if strings.Contains(string(text), words) {
			a.signals <- signal
		}
	}
	return a.read.Write(text)
}

func TestASignalReachesTheCommandAndEndsTheTries(t *testing.T) {
	for _, test := range []struct {
		name   string
		orders []string
		send   map[string]os.Signal // by the words after which each one comes
		code   int
		said   string // the last thing that this program says, or nothing
	}{
		{"the command takes each one, and ends as it wants", []string{"catch", "0"},
			map[string]os.Signal{"out catch": os.Interrupt, "caught": syscall.SIGTERM}, int(syscall.SIGTERM),
			"exit status 15"},
		{"the command dies by it", []string{"hang", "0"},
			map[string]os.Signal{"out hang": syscall.SIGTERM}, 128 + int(syscall.SIGTERM),
			"signal: terminated"},
		{"the command ends well all the same", []string{"finish", "7"},
			map[string]os.Signal{"out finish": os.Interrupt}, 0, ""},
		{"it comes in a pause", []string{"7", "0"},
			map[string]os.Signal{"try 1 of 3": os.Interrupt}, 7,
			"it was told to end: interrupt"},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := call{signals: make(chan os.Signal, 4)}
				stdout, stderr := at{signals: c.signals, send: test.send}, at{signals: c.signals, send: test.send}
				c.stdout, c.stderr = &stdout, &stderr
				if code := c.run(t, test.orders...); code != test.code || c.runs != 1 || c.took != 0 {
					t.Errorf("%d runs in %s ended with %d; want one and %d", c.runs, c.took, code, test.code)
				}
				said := ""
				for line := range strings.Lines(stderr.read.String()) {
					if what, mine := strings.CutPrefix(line, "retry: "); mine {
						said, _, _ = strings.Cut(what, ": "+os.Args[0])
					}
				}
				if said != test.said {
					t.Errorf("it said %q; want %q", said, test.said)
				}
			})
		})
	}
}

func TestASignalThatComesAsTheCommandStartsIsNotLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		signals := make(chan os.Signal, 1)
		signals <- syscall.SIGTERM
		if code := run([]string{"sleep", "5"}, signals, io.Discard, io.Discard); code != 128+int(syscall.SIGTERM) {
			t.Errorf("it ended with %d", code)
		}
	})
}
