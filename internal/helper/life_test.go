// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// alive is the variable with the file that keeps the programs of a test alive:
// they end when it goes, so none of them outlives its test.
const alive = "ALIVE"

// serve is a Docker that answers, and that at its first answer is not ready yet. It says who
// it is, where it looks for its programs and what is in the files that Docker reads, and
// nobody but its owner may use its socket.
func serve() int {
	for _, path := range strings.Fields(os.Getenv("READS")) {
		text, err := os.ReadFile(path)
		fmt.Fprintf(os.Stderr, "Docker reads %s: %q, %v\n", path, text, err)
	}
	fmt.Fprintln(os.Stderr, "Docker looks in", os.Getenv("PATH"))
	syscall.Umask(0o177)
	listener, err := net.Listen("unix", os.Getenv("SOCKET"))
	if err != nil {
		panic(err)
	}
	var asked atomic.Int32
	go func() {
		panic(http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if asked.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			fmt.Fprintln(os.Stderr, "Docker serves")
		})))
	}()
	fmt.Fprintln(os.Stderr, "Docker is", os.Getpid())
	stay()
	return 1
}

// stay waits until the test of a program ends.
func stay() {
	again := time.NewTicker(10 * time.Millisecond)
	defer again.Stop()
	for range 12000 { // Two minutes, which is longer than any test waits.
		if _, err := os.Stat(os.Getenv(alive)); err != nil {
			return
		}
		<-again.C
	}
}

// work is what the program of a runner does.
func work(act string) int {
	switch act {
	case "end with 7":
		fmt.Println("the job is done")
		return 7
	case "leave":
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "ACT=stay")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			panic(err)
		}
		return 7
	case "stay":
		stay()
	case "say goodbye":
		return sayGoodbye()
	}
	return 0
}

// sayGoodbye goes on after a stop, as long as its folder has the file of the job. Its code
// is 10 and the number of stops that it was told of.
func sayGoodbye() int {
	told, again := make(chan os.Signal, 100), time.NewTicker(10*time.Millisecond)
	defer again.Stop()
	signal.Notify(told, syscall.SIGTERM)
	fmt.Println("it works")
	for stops := 0; ; {
		select {
		case <-told:
			stops++
			if stops == 1 {
				fmt.Println("it was told to stop")
			}
		case <-again.C:
			if _, err := os.Stat("job"); err != nil {
				return 10 + min(stops, 90)
			}
		}
	}
}

// life is a capsule in a place of its own, whose programs are acts.
type life struct {
	t       *testing.T
	order   protocol.Order
	capsule Capsule
	gateway netip.Addr // the one that the route was asked for
	started []string   // the programs that were started as the user of the image
	docker  bool       // its Docker is started, and lives until the test ends

	credential io.WriteCloser
	words      *bufio.Reader
	log        *notes
	ended      chan int
}

// theGateway is the one that each order names.
var theGateway = netip.MustParseAddr("10.1.0.2")

// newLife gives a capsule whose image has all, whose Docker answers, whose runner
// says its version, and whose order says what the runner then does. No program is
// asked for the version, since the product gives it a time to answer and a test may
// run on a machine of any speed.
func newLife(t *testing.T, act string) *life {
	t.Helper()
	root, bin, o := image(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(root + "/dockerd"); err != nil {
		t.Fatal(err)
	}
	for name := range acts {
		if err := os.Symlink(self, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	put(t, root+"/Runner.Listener", "", 0o755)
	put(t, root+"/job", "", 0o644)
	t.Chdir(t.TempDir()) // The path of a socket has to be a short one.
	o.Version, o.Gateway, o.Wait = protocol.Version, theGateway, 3600
	o.Listener, o.Runner = root+"/Runner.Listener", []string{root + "/run.sh"}
	o.Variables = append(
		o.Variables,
		"dockerd=serve", "run.sh="+act, "SOCKET=docker.sock",
		alive+"="+put(t, root+"/alive", "", 0o644),
		"GORACE=atexit_sleep_ms=0", // Or each program takes a second to end.
	)
	put(t, "cgroup/cgroup.procs", "1\n", 0o644)
	put(t, "cgroup/cgroup.controllers", "cpu memory\n", 0o644)
	put(t, "resolv.conf", "nameserver 127.0.0.11\n", 0o644)
	put(t, "proc/9/stat", "9 (Runner.Worker) S 5 0", 0o644)

	l := &life{t: t, order: o, docker: true, log: &notes{}, ended: make(chan int, 1)}
	in, credential := io.Pipe()
	heard, words := io.Pipe()
	read, log, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	l.credential, l.words = credential, bufio.NewReader(heard)
	l.capsule = Capsule{in: in, words: words, log: log, at: place{
		root: ".", order: "order.json", bin: bin, cgroup: "cgroup", names: "resolv.conf", socket: "docker.sock", processes: "proc",
		route: func(gateway netip.Addr) error { l.gateway = gateway; return nil },
		chown: func(string, int, int) error { return nil },
		run: func(command *exec.Cmd) error {
			l.start(command)
			_, err := fmt.Fprintln(command.Stdout, theVersion)
			return err
		},
		start: func(command *exec.Cmd) error {
			l.start(command)
			return command.Start()
		},
	}}
	all := make(chan struct{})
	go func() {
		if _, err := io.Copy(l.log, read); err != nil {
			t.Error(err)
		}
		close(all)
	}()
	t.Cleanup(func() {
		_ = credential.Close()
		_ = heard.Close()
		if l.docker {
			l.dockerFalls()
		}
		_, _ = os.Remove(root+"/alive"), os.Remove(root+"/job")
		_ = log.Close()
		l.within(func() error { <-all; return nil }) // Each program that held the log has ended.
	})
	return l
}

// gives adds a variable of the profile.
func (l *life) gives(variable string) {
	l.order.Overrides = append(l.order.Overrides, secret.Hide(variable))
}

// start notes a program that the capsule starts as the user of its image.
func (l *life) start(command *exec.Cmd) {
	if command.SysProcAttr == nil || command.SysProcAttr.Credential == nil {
		l.t.Errorf("%s is started as the user of the helper", command)
	}
	command.SysProcAttr = nil // Only root makes another user of a program.
	l.started = append(l.started, filepath.Base(command.Path))
}

// run begins the life of the capsule.
func (l *life) run(ctx context.Context) {
	l.t.Helper()
	text, err := l.order.Encode()
	if err != nil {
		l.t.Fatal(err)
	}
	put(l.t, "order.json", string(text), 0o600)
	go func() {
		l.ended <- l.capsule.Run(ctx)
		if words, ok := l.capsule.words.(io.Closer); ok {
			_ = words.Close()
		}
	}()
}

// begins runs the capsule and gives it its credential once it is ready.
func (l *life) begins(ctx context.Context) {
	l.t.Helper()
	l.run(ctx)
	l.hears(saysReady)
	if _, err := io.WriteString(l.credential, marked+"\n"); err != nil {
		l.t.Fatal(err)
	}
}

// jobEnds lets a runner that says goodbye end, and wants the exit code of its capsule.
func (l *life) jobEnds(want int) {
	l.t.Helper()
	if err := os.Remove(l.order.Folder + "/job"); err != nil {
		l.t.Fatal(err)
	}
	l.ends(want)
}

func (l *life) within(wait func() error) {
	l.t.Helper()
	if err := within(l.t, wait); err != nil {
		l.t.Fatal(err)
	}
}

// hears wants the next word of the capsule, by how it begins.
func (l *life) hears(want string) {
	l.t.Helper()
	l.within(func() error {
		got, err := l.words.ReadString('\n')
		if err != nil || !strings.HasPrefix(got, want) {
			return errors.Join(fmt.Errorf("it says %q, and not %q", got, want), err)
		}
		return nil
	})
}

// ends wants no more words, and then an exit code.
func (l *life) ends(want int) {
	l.t.Helper()
	l.within(func() error {
		if more, err := io.ReadAll(l.words); err != nil || len(more) > 0 {
			return errors.Join(fmt.Errorf("it also says %q", more), err)
		}
		if got := <-l.ended; got != want {
			return fmt.Errorf("it ends with %d, and not %d; its log is %q", got, want, l.log.lines())
		}
		return nil
	})
}

// logs waits until a line of the log has a text, and gives that line.
func (l *life) logs(text string) string {
	l.t.Helper()
	line := ""
	l.within(func() error {
		again := time.NewTicker(time.Millisecond)
		defer again.Stop()
		for ; ; <-again.C {
			lines := l.log.lines()
			if at := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, text) }); at >= 0 {
				line = strings.TrimSpace(lines[at])
				return nil
			}
		}
	})
	return line
}

// dockerFalls ends the Docker of the capsule, and waits until the capsule has
// taken its end.
func (l *life) dockerFalls() {
	l.t.Helper()
	l.docker = false
	pid, err := strconv.Atoi(strings.TrimPrefix(l.logs("Docker is "), "Docker is "))
	if err != nil {
		l.t.Fatal(err)
	}
	l.within(func() error { return untilGone(pid, func() error { return syscall.Kill(pid, syscall.SIGKILL) }) })
}

// untilGone does something until a process is no more, its end taken too.
func untilGone(pid int, end func() error) error {
	again := time.NewTicker(time.Millisecond)
	defer again.Stop()
	for ; ; <-again.C {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return nil
		}
		if err := end(); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
	}
}
