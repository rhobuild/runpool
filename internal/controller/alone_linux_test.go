// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/state"
)

func TestOneProgramHasTheNameOfAnInstance(t *testing.T) {
	t.Parallel()
	// The names are of the whole machine, where another run of this test may go on.
	one, another := rand.Text(), rand.Text()
	has := func(instance string) io.Closer {
		t.Helper()
		name, err := take(t.Context(), instance)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { name.Close() })
		return name
	}
	first := has(one)
	if _, err := take(t.Context(), one); !errors.Is(err, ErrNotAlone) {
		t.Errorf("a second program gets %v; want %v", err, ErrNotAlone)
	}
	has(another)
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	has(one)
}

// TestAnOpenStateHasTheNameOfItsInstance, for a controller and for a command in its place,
// until it is closed. Whoever asks the kernel finds it for as long.
func TestAnOpenStateHasTheNameOfItsInstance(t *testing.T) {
	t.Parallel()
	e := enginetest.New(t, enginetest.Machine())
	e.Inside(engine.Self{Container: "ours", OnMachine: true})
	dir, instance := t.TempDir(), ""
	for _, by := range []func() (*state.Store, error){ // The first one makes the store.
		func() (*state.Store, error) { return OpenState(t.Context(), dir, e, slog.New(slog.DiscardHandler)) },
		func() (*state.Store, error) { return TakeState(t.Context(), dir, instance, e) },
	} {
		store, err := by()
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		instance = store.Instance()
		runs := func(want bool) {
			t.Helper()
			if found, err := Running(os.DirFS("/proc"), instance); found != want || err != nil {
				t.Errorf("that a controller runs is %t, %v; want %t", found, err, want)
			}
		}
		runs(true)
		if _, err := take(t.Context(), instance); !errors.Is(err, ErrNotAlone) {
			t.Errorf("while it is open another program gets %v; want %v", err, ErrNotAlone)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		runs(false)
		name, err := take(t.Context(), instance)
		if err != nil {
			t.Fatal(err)
		}
		name.Close()
	}
}

// TestTheNameOfAnInstanceIsThatOfEachVersion: with another name, or another kind of socket, a
// controller finds none of an earlier version, and removes what that one leads.
func TestTheNameOfAnInstanceIsThatOfEachVersion(t *testing.T) {
	t.Parallel()
	instance := rand.Text()
	earlier, err := new(net.ListenConfig).Listen(t.Context(), "unix", "@runpool-controller-"+instance)
	if err != nil {
		t.Fatal(err)
	}
	defer earlier.Close()
	if _, err := take(t.Context(), instance); !errors.Is(err, ErrNotAlone) {
		t.Errorf("beside an earlier version this one gets %v; want %v", err, ErrNotAlone)
	}
}

// TestAKilledControllerLeavesItsName runs again as a process of its own, which has the name
// until it is killed. No other test runs beside it: a program that was just started has a copy of
// each open file for a moment, and with it the name that another test gives back and takes again.
func TestAKilledControllerLeavesItsName(t *testing.T) {
	const variable = "CONTROLLER_TEST_INSTANCE"
	if instance := os.Getenv(variable); instance != "" {
		name, err := take(t.Context(), instance)
		if err != nil {
			t.Fatal(err)
		}
		defer name.Close() // Without this the name goes when nobody refers to it any more.
		fmt.Println("it has the name")
		// Nothing comes. Go ends a program by itself once nothing in it can go on.
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			t.Error(err)
		}
		return
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	instance := rand.Text()
	child := exec.CommandContext(t.Context(), self, "-test.run=^"+t.Name()+"$")
	child.Env = append(os.Environ(), variable+"="+instance)
	if _, err := child.StdinPipe(); err != nil { // which stays open until the child has ended
		t.Fatal(err)
	}
	said, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(said).ReadString('\n'); err != nil || line != "it has the name\n" {
		t.Errorf("the other process says %q, %v", line, err)
	}
	if _, err := take(t.Context(), instance); !errors.Is(err, ErrNotAlone) {
		t.Errorf("while it lives this one gets %v; want %v", err, ErrNotAlone)
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err == nil {
		t.Error("it was not killed")
	}
	name, err := take(t.Context(), instance)
	if err != nil {
		t.Fatal(err)
	}
	name.Close()
}
