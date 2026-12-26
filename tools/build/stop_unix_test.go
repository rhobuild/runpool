// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package main

import (
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestMain lets this program stand for the command, and for a go that does not end.
func TestMain(m *testing.M) {
	address, called := os.LookupEnv("BUILD_TEST_CALL")
	if filepath.Base(os.Args[0]) == "go" {
		call, err := net.Dial("tcp", address)
		if err == nil {
			_, err = io.ReadAll(call) // until the end of this program closes it
		}
		panic(err)
	}
	if called {
		os.Args = os.Args[:1]
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// TestACallThatIsStoppedEndsByItself: a verb takes away what it made, such as a container
// with every right, only when the signal does not end the program. A terminal that closes
// sends SIGHUP.
func TestACallThatIsStoppedEndsByItself(t *testing.T) {
	this, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(signal.String(), func(t *testing.T) {
			t.Parallel()
			listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			bin := t.TempDir()
			if err := os.Symlink(this, filepath.Join(bin, "go")); err != nil {
				t.Fatal(err)
			}
			command := exec.CommandContext(t.Context(), this)
			command.Env = append(os.Environ(), "BUILD_TEST_CALL="+listener.Addr().String(), "PATH="+bin)
			if err := errors.Join(listener.SetDeadline(time.Now().Add(time.Minute)), command.Start()); err != nil {
				t.Fatal(err)
			}
			hangs, err := listener.Accept()
			if err != nil {
				t.Fatalf("it asked nothing of Go: %v", err)
			}
			defer hangs.Close()
			if err := command.Process.Signal(signal); err != nil {
				t.Fatal(err)
			}
			if err := command.Wait(); err == nil || command.ProcessState.ExitCode() != 1 {
				t.Errorf("it ended with %v, and not by itself", command.ProcessState)
			}
		})
	}
}
