// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package main

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// What a program leaves behind may hold its output, and never the call.
func TestAnOutputThatIsHeldEndsToo(t *testing.T) {
	t.Parallel()
	began := time.Now()
	_, err := plant(t, nil).start(t.Context(), ".", nil, "sh", "-c", "sleep 30 &")
	if took := time.Since(began); !errors.Is(err, exec.ErrWaitDelay) || took > 20*time.Second {
		t.Errorf("it took %s: %v", took, err)
	}
}

// A terminal that closes sends SIGHUP to this command, and to nothing that it
// started. The test that hangs holds a connection, which its end alone closes.
func TestNothingOutlivesACallThatIsEnded(t *testing.T) {
	t.Parallel()
	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(signal.String(), func(t *testing.T) {
			t.Parallel()
			listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			planted := plant(t, map[string]string{
				"go.mod": "module example.test/a\n\ngo 1.25\n",
				"a_test.go": "package a\n\nimport (\n\t\"io\"\n\t\"net\"\n\t\"testing\"\n)\n\nfunc TestHangs(t *testing.T) {\n" +
					"\tcall, err := net.Dial(\"tcp\", \"" + listener.Addr().String() + "\")\n\tif err == nil {\n\t\t_, err = io.ReadAll(call)\n\t}\n\tt.Fatal(err)\n}\n",
			})
			if out, err := exec.Command("git", "init", "-q", planted.root).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			var out strings.Builder
			command := exec.CommandContext(ctx, os.Args[0])
			command.Dir, command.Stdout = planted.root, &out
			command.Env = append(os.Environ(), "CHECK_TEST_CALL=test ./...")
			if err := command.Start(); err != nil {
				t.Fatal(err)
			}
			hangs, err := accept(listener, time.Minute)
			if err != nil {
				t.Fatalf("no test began: %v", err)
			}
			defer hangs.Close()
			if err := command.Process.Signal(signal); err != nil {
				t.Fatal(err)
			}
			exit, failed := errors.AsType[*exec.ExitError](command.Wait())
			if !failed || code(exit.ExitCode()) != stopped {
				t.Errorf("ended with %s and said\n%s", command.ProcessState, out.String())
			}
			if err := hangs.SetReadDeadline(time.Now().Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
			if _, err := hangs.Read(make([]byte, 1)); errors.Is(err, os.ErrDeadlineExceeded) {
				t.Error("the test goes on after the call")
			}
		})
	}
}

// The builder of an image has every right on its engine, so a call that ends takes it
// away, and does not only end who made it.
func TestAMakingThatIsStoppedPutsItsBuilderAway(t *testing.T) {
	builder := filepath.Join(t.TempDir(), "builder")
	planted := engined(t, map[string]string{
		built: "to come", host + "remade.waits": builder, "dist/linux/amd64/runpool-tools/iptables": "", "dist/linux/arm64/runpool-tools/iptables": "",
	})
	digest := draw(t, planted.path(built), "runs")
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan verdict, 1)
	go func() { ended <- planted.remake(ctx, digest) }()
	there := func() bool { _, err := os.Stat(builder); return err == nil }
	if !comes(there) {
		t.Fatal("no builder was made")
	}
	stop()
	if v := <-ended; !errors.Is(v.err, context.Canceled) || there() {
		t.Errorf("it ended with %v, and that the builder is there is %t", v.err, there())
	}
}

// One that does not end when it is asked is killed, and what it started too.
func TestPatienceHasAnEnd(t *testing.T) {
	t.Parallel()
	planted := plant(t, nil)
	planted.patience = 6 * time.Second // over what a program with none has
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	began := make(chan time.Time, 1)
	go func() {
		comes(func() bool { _, err := os.Stat(planted.path("ready")); return err == nil })
		began <- time.Now()
		stop()
	}()
	_, err := planted.start(ctx, planted.root, nil, "sh", "-c", `trap "" INT; sleep 600 & echo $! >part; mv part ready; wait`)
	if took := time.Since(<-began); !errors.Is(err, context.Canceled) || took < planted.patience || took > 30*time.Second {
		t.Errorf("it took %s: %v", took, err)
	}
	text, err := os.ReadFile(planted.path("ready"))
	if err != nil {
		t.Fatal(err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(string(text)))
	if err != nil {
		t.Fatal(err)
	}
	if !comes(func() bool { return errors.Is(syscall.Kill(child, 0), syscall.ESRCH) }) {
		t.Errorf("what it started goes on, and was ended by hand: %v", syscall.Kill(child, syscall.SIGKILL))
	}
}

// comes looks until something is so, for a minute at most.
func comes(so func() bool) bool {
	look := time.NewTicker(10 * time.Millisecond)
	defer look.Stop()
	for end := time.After(time.Minute); !so(); {
		select {
		case <-look.C:
		case <-end:
			return false
		}
	}
	return true
}

func accept(listener *net.TCPListener, within time.Duration) (net.Conn, error) {
	if err := listener.SetDeadline(time.Now().Add(within)); err != nil {
		return nil, err
	}
	return listener.Accept()
}
