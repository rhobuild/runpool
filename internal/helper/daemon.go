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
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// Socket is where Docker listens when nobody tells it another place, and where
// the runner and every tool of a job look for it.
const Socket = "/var/run/docker.sock"

// daemonTime is how long Docker has to answer.
const daemonTime = 2 * time.Minute

// errNoTime is why the wait for Docker ends when no one told it to.
var errNoTime = had(daemonTime)

// daemon is the Docker of a job.
type daemon struct {
	pid  int
	said last
	// done is closed when Docker ended, so that whoever looks later sees it too.
	// From then on err says how.
	done chan struct{}
	err  error
	// read is closed when its log is at its end, which may be after done.
	read chan struct{}
}

// startDaemon starts the Docker of the image, with the variables of the job
// and no option: one that an operator's daemon.json also has would stop it.
func startDaemon(o protocol.Order, log io.Writer) (*daemon, error) {
	variables := o.AllVariables()
	path := dockerPath(protocol.BinFolder, variables)
	program, ok := find("dockerd", path)
	if !ok {
		return nil, errors.New("there is no dockerd on its path")
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	d := &daemon{done: make(chan struct{}), read: make(chan struct{})}
	cmd := exec.Command(program) //nolint:noctx // a stop must not end it while the runner says goodbye
	cmd.Env = append(variables, "PATH="+path)
	cmd.Stdout, cmd.Stderr = writer, writer
	err = cmd.Start()
	_ = writer.Close() // Docker has its own.
	if err != nil {
		_ = reader.Close() // Nobody writes to it.
		return nil, err
	}
	d.pid = cmd.Process.Pid
	go func() {
		_, _ = io.Copy(io.MultiWriter(&d.said, log), reader) //nolint:errcheck // a log that fails ends no Docker
		_ = reader.Close()
		close(d.read)
	}()
	go func() { d.ended(cmd.Wait()) }()
	return d, nil
}

// ended tells that Docker ended, once its last words are read. Their reading has
// no end while a program that Docker left holds the pipe, or while the log takes
// nothing, so it is not waited for longer than a second.
func (d *daemon) ended(how error) {
	// A job counts on Docker, so an end is an error whatever its code.
	d.err = cmp.Or(how, errors.New("exit status 0"))
	select {
	case <-d.read:
	case <-time.After(time.Second):
	}
	close(d.done)
}

// answers waits until Docker answers on its socket. When Docker ends before, or
// the wait does, the error says why and has the last words of Docker, which is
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

// why adds the last words of Docker to a reason.
func (d *daemon) why(what string, reason error) error { return d.said.why(what, reason) }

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

// mayUse says whether a user may speak to Docker, by what the kernel asks: the
// right to write to the socket, and to pass each folder above it.
func mayUse(socket string, id identity) (bool, error) {
	may, err := has(id, 0o222, socket)
	for path := socket; may && err == nil && path != filepath.Dir(path); {
		path = filepath.Dir(path)
		may, err = has(id, 0o111, path)
	}
	return may, err
}

// has says whether a user has a right to a file. As the kernel does, it asks the
// first that the user is: the owner, one of the group, or another. Root has all.
func has(id identity, right os.FileMode, path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false, fmt.Errorf("nobody says who owns %s", path)
	}
	right &= info.Mode().Perm()
	switch {
	case id.user == 0:
		return true, nil
	case id.user == stat.Uid:
		return right&0o700 != 0, nil
	case id.group == stat.Gid || slices.Contains(id.groups, stat.Gid):
		return right&0o070 != 0, nil
	default:
		return right&0o007 != 0, nil
	}
}

// kept is how much of what a program says is kept beside its log: as much as fits in
// a word of the helper. Docker says why it falls twice, in its log and after it.
const kept = protocol.MaxLine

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

// words gives what was said after the last line of the log, in one line, or that
// line when nothing was. Docker falls with one error, which is of several lines
// when it has the answer of iptables in it.
func (l *last) words() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var words []string
	logged := false
	for line := range strings.Lines(string(l.text)) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		ofLog := strings.HasPrefix(line, "time=") || strings.HasPrefix(line, "{")
		if ofLog || logged {
			words = nil
		}
		words, logged = append(words, line), ofLog
	}
	return strings.Join(words, " ")
}

// why adds the last words to a reason.
func (l *last) why(what string, reason error) error {
	if words := l.words(); words != "" {
		return fmt.Errorf("%s: %w: %s", what, reason, words)
	}
	return fmt.Errorf("%s: %w, and it said nothing", what, reason)
}
