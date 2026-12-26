// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package main

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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
		if code := run(t.Context(), []string{"sleep", "5"}, signals, io.Discard, io.Discard); code != 128+int(syscall.SIGTERM) {
			t.Errorf("it ended with %d", code)
		}
	})
}

// TestTheProgramHearsBothSignalsAndEndsWithTheCode calls the program and not
// run: a main that hears no signal, or that drops the code, would end with 0
// for a command that failed, and no other test here would see it.
func TestTheProgramHearsBothSignalsAndEndsWithTheCode(t *testing.T) {
	program := exec.Command(os.Args[0], os.Args[0], "catch", "0")
	program.Env = append(os.Environ(), whole+"=1", ledger+"="+filepath.Join(t.TempDir(), "ledger"))
	stdout, err := program.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := program.Start(); err != nil {
		t.Fatal(err)
	}
	var wrote []string
	for lines := bufio.NewScanner(stdout); lines.Scan(); {
		wrote = append(wrote, lines.Text())
		if next, ok := map[string]os.Signal{"out catch": os.Interrupt, "caught": syscall.SIGTERM}[lines.Text()]; ok {
			if err := program.Process.Signal(next); err != nil {
				t.Error(err)
			}
		}
	}
	exit, failed := errors.AsType[*exec.ExitError](program.Wait())
	if !failed || exit.ExitCode() != int(syscall.SIGTERM) || strings.Join(wrote, " ") != "out catch caught" {
		t.Errorf("it wrote %q and ended with %s; want the code %d", wrote, program.ProcessState, syscall.SIGTERM)
	}
}
