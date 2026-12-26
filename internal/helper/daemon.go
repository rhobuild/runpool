// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/order"
)

// Socket is where Docker listens when nobody tells it another place, and where
// the runner and every tool of a job look for it.
const Socket = "/var/run/docker.sock"

// daemonTime is how long Docker has to answer.
const daemonTime = 2 * time.Minute

// errNoTime is why the wait for Docker ends when no one told it to.
var errNoTime = fmt.Errorf("it had %v", daemonTime)

// daemon is the Docker of a job.
type daemon struct {
	pid  int
	said last
	// done is closed when Docker ended, so that whoever looks later sees it too.
	// From then on err says how.
	done chan struct{}
	err  error
}

// startDaemon starts the Docker of the image, with the variables of the image
// and no option: one that an operator's daemon.json also has would stop it.
func startDaemon(o order.Order, log io.Writer) (*daemon, error) {
	path := dockerPath(order.BinFolder, o.Variables)
	program, ok := find("dockerd", path)
	if !ok {
		return nil, errors.New("the image has no dockerd")
	}
	d := &daemon{done: make(chan struct{})}
	cmd := exec.Command(program) //nolint:noctx // a stop must not end it while the runner says goodbye
	cmd.Env = slices.Concat(o.Variables, []string{"PATH=" + path})
	cmd.Stderr = io.MultiWriter(&d.said, log)
	cmd.Stdout = cmd.Stderr
	// What Docker starts writes to the same pipe. The end of Docker is heard
	// though a program that it left holds the pipe open.
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	d.pid = cmd.Process.Pid
	go func() {
		// A job counts on Docker, so an end is an error whatever its code.
		d.err = cmp.Or(cmd.Wait(), errors.New("exit status 0"))
		close(d.done)
	}()
	return d, nil
}

// answers waits until Docker answers on its socket. When Docker ends before, or
// the wait does, the error says why and has the last line of Docker, which is
// where it names what it refuses.
func (d *daemon) answers(ctx context.Context, socket string) error {
	ctx, cancel := context.WithTimeoutCause(ctx, daemonTime, errNoTime)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", socket)
		},
		DisableKeepAlives: true,
	}}
	look := time.NewTicker(100 * time.Millisecond)
	defer look.Stop()
	for {
		if ping(ctx, client) == nil {
			return nil
		}
		select {
		case <-d.done:
			return d.why("Docker ended before it answered", d.err)
		case <-ctx.Done():
			return d.why("Docker did not answer", context.Cause(ctx))
		case <-look.C:
		}
	}
}

// why adds the last line of Docker to a reason.
func (d *daemon) why(what string, reason error) error {
	if line := d.said.line(); line != "" {
		return fmt.Errorf("%s: %w: %s", what, reason, line)
	}
	return fmt.Errorf("%s: %w, and it said nothing", what, reason)
}

func ping(ctx context.Context, client *http.Client) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/_ping", nil)
	if err != nil {
		return err
	}
	answer, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = answer.Body.Close() }() // Its code is all that is asked.
	if answer.StatusCode != http.StatusOK {
		return errors.New(answer.Status)
	}
	return nil
}

// mayUse says whether a user may speak to Docker. It reads who owns the socket as
// the kernel does, which asks for the right to write alone, and asks it of the
// first that the user is: the owner, one of the group, or another. Root always
// may.
func mayUse(socket string, id identity) (bool, error) {
	info, err := os.Stat(socket)
	if err != nil {
		return false, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false, fmt.Errorf("nobody says who owns %s", socket)
	}
	mode := info.Mode().Perm()
	switch {
	case id.user == 0:
		return true, nil
	case id.user == stat.Uid:
		return mode&0o200 != 0, nil
	case id.group == stat.Gid || slices.Contains(id.groups, stat.Gid):
		return mode&0o020 != 0, nil
	default:
		return mode&0o002 != 0, nil
	}
}

// kept is how much of what Docker says is kept beside its log.
const kept = 1 << 10

// last keeps the end of all that is written to it. Docker may write while
// another reads.
type last struct {
	mu   sync.Mutex
	text []byte
}

func (l *last) Write(text []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.text = append(l.text, text...)
	l.text = slices.Delete(l.text, 0, max(0, len(l.text)-kept))
	return len(text), nil
}

// line gives the last line that says something.
func (l *last) line() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	text := strings.TrimSpace(string(l.text))
	return strings.TrimSpace(text[strings.LastIndexByte(text, '\n')+1:])
}
