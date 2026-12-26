// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// ledger names a file. The command that the tests repeat is this program: with
// ledger set it adds a line there for each time that it runs, and does what its
// argument of that number says.
const ledger = "RUNPOOL_TEST_LEDGER"

// whole makes of the binary of the tests the program itself, from main.
const whole = "RUNPOOL_TEST_WHOLE"

func TestMain(m *testing.M) {
	if os.Getenv(whole) != "" {
		if err := os.Unsetenv(whole); err != nil { // the command that it repeats is not the program
			panic(err)
		}
		main()
		os.Exit(0) // what a main that comes back ends with
	}
	if file := os.Getenv(ledger); file != "" {
		os.Exit(command(file, os.Args[1:]))
	}
	os.Exit(m.Run())
}

func command(file string, orders []string) int {
	signals := make(chan os.Signal, 4)
	body, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) { // the first time there is none
		panic(err)
	}
	order := orders[bytes.Count(body, []byte("\n"))]
	if order == "catch" || order == "finish" {
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	}
	if err := os.WriteFile(file, append(body, order+"\n"...), 0o600); err != nil {
		panic(err)
	}
	fmt.Println("out " + order)
	fmt.Fprintln(os.Stderr, "err "+order)
	switch order {
	case "read":
		input, err := io.ReadAll(os.Stdin)
		if err != nil {
			panic(err)
		}
		fmt.Printf("%q\n", input)
		return 0
	case "finish":
		next(signals)
		return 0
	case "catch": // it ends at the second signal, whose number it gives
		next(signals)
		fmt.Println("caught")
		return int(next(signals).(syscall.Signal))
	case "hang": // no signal gets to the channel: one ends the command itself
		next(signals)
		return 0
	}
	code, err := strconv.Atoi(order)
	if err != nil {
		panic(err)
	}
	return code
}

// patience ends a command that waits for a signal that never comes, so that the
// test fails and does not hang. No test that passes gets to it.
const patience = 30 * time.Second

func next(signals <-chan os.Signal) os.Signal {
	select {
	case one := <-signals:
		return one
	case <-time.After(patience):
		return syscall.Signal(99)
	}
}

// call is one call of this program, with the command of the tests.
type call struct {
	signals        chan os.Signal
	stdout, stderr io.Writer
	runs           int
	took           time.Duration
}

func (c *call) run(t *testing.T, orders ...string) int {
	t.Helper()
	file := filepath.Join(t.TempDir(), "ledger")
	t.Setenv(ledger, file)
	t.Setenv("GORACE", "atexit_sleep_ms=0") // the detector would hold each command for a second
	start := time.Now()
	code := run(t.Context(), append([]string{os.Args[0]}, orders...), c.signals, c.stdout, c.stderr)
	c.took = time.Since(start)
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	c.runs = bytes.Count(body, []byte("\n"))
	return code
}

func TestACommandIsRepeatedUntilItEndsWell(t *testing.T) {
	for _, test := range []struct {
		name, orders string
		code, runs   int
		took         time.Duration
	}{
		{"it works", "0", 0, 1, 0},
		{"the third try works", "7 8 0", 0, 3, 20 * time.Second},
		{"no try works, and the code is that of the last", "7 8 9 0", 9, 3, 20 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr strings.Builder
			var c call
			var code int
			synctest.Test(t, func(t *testing.T) {
				c = call{stdout: &stdout, stderr: &stderr}
				code = c.run(t, strings.Fields(test.orders)...)
			})
			if code != test.code || c.runs != test.runs || c.took != test.took {
				t.Errorf("%d runs in %s ended with %d; want %d in %s and %d", c.runs, c.took, code, test.runs, test.took, test.code)
			}
			var out, err strings.Builder
			for i, order := range strings.Fields(test.orders)[:test.runs] {
				fmt.Fprintf(&out, "out %s\n", order)
				fmt.Fprintf(&err, "err %s\n", order)
				if i < 2 && order != "0" {
					fmt.Fprintf(&err, "retry: try %d of 3: exit status %s, and the next comes in 10s: %s %s\n", i+1, order, os.Args[0], test.orders)
				}
			}
			if test.code != 0 {
				fmt.Fprintf(&err, "retry: after 3 tries: exit status %d: %s %s\n", test.code, os.Args[0], test.orders)
			}
			if stdout.String() != out.String() || stderr.String() != err.String() {
				t.Errorf("it wrote\n%s\nand in its error\n%s\nwant\n%s\nand\n%s", &stdout, &stderr, &out, &err)
			}
		})
	}
}

func TestWhatDoesNotStartIsNotRepeated(t *testing.T) {
	folder := t.TempDir()
	for _, test := range []struct {
		name string
		args []string
		code int
		said string
	}{
		{"no command", nil, 2, "usage: go tool retry COMMAND"},
		{"one that is nowhere", []string{"no-such-program", "x"}, 127, `retry: exec: "no-such-program": executable file not found in`},
		{"a path that is no program", []string{folder}, 127, "retry: "},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var stderr strings.Builder
				start := time.Now()
				code := run(t.Context(), test.args, nil, io.Discard, &stderr)
				if took := time.Since(start); code != test.code || took != 0 || !strings.HasPrefix(stderr.String(), test.said) ||
					strings.Count(stderr.String(), "\n") != 1 {
					t.Errorf("it ended with %d in %s and said %q", code, took, &stderr)
				}
			})
		})
	}
}

func TestTheCommandGetsNoInput(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func(stdin *os.File) { os.Stdin = stdin; _ = read.Close() }(os.Stdin)
	os.Stdin = read
	_, err = write.WriteString("input")
	if err := errors.Join(err, write.Close()); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		var stdout strings.Builder
		(&call{stdout: &stdout, stderr: io.Discard}).run(t, "read")
		if want := "out read\n\"\"\n"; stdout.String() != want {
			t.Errorf("the command wrote %q; want %q", stdout.String(), want)
		}
	})
}

// broken takes nothing of what a command writes.
type broken struct{}

func (broken) Write([]byte) (int, error) { return 0, errors.New("the disk is full") }

func TestOutputThatIsLostIsNoSuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		if code := (&call{stdout: broken{}, stderr: io.Discard}).run(t, "0", "0", "0"); code != 1 {
			t.Errorf("it ended with %d", code)
		}
	})
}
