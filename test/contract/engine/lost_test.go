// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine_test

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/docker"
)

// lost gives the adapter on a socket of this test that leads to the one of Docker, and
// what cuts every connection there, as when Docker is killed. The Docker of the machine
// goes on, since the others need it.
func lost(t *testing.T) (through engine.Engine, lose func() (back func())) {
	t.Helper()
	address := socket()
	folder, err := os.MkdirTemp("", "lost") // the path of a socket has to be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(folder); err != nil {
			t.Error(err)
		}
	})
	ours := filepath.Join(folder, "docker.sock")
	listener, err := net.Listen("unix", ours)
	if err != nil {
		t.Fatal(err)
	}
	w := &way{listener: listener, asked: make(chan struct{}, 6)} // one for each call of the case
	go w.lead(address)
	t.Cleanup(w.cut)
	t.Setenv("DOCKER_HOST", "unix://"+ours)
	e, err := docker.NewEngine(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, func() func() {
		w.stands(t)
		w.cut()
		return func() {} // the case has an engine of its own, which was never away
	}
}

// way is what stands between the adapter and Docker.
type way struct {
	listener net.Listener
	asked    chan struct{} // for each question that lasts
	mu       sync.Mutex
	open     []net.Conn
	gone     bool
}

func (w *way) lead(address string) {
	for {
		near, err := w.listener.Accept()
		if err != nil {
			return // It was cut.
		}
		far, err := net.Dial("unix", address)
		if err != nil {
			near.Close()
			continue
		}
		if !w.keep(near, far) {
			return
		}
		go func() { _, _ = io.Copy(near, far) }()                  //nolint:errcheck // how it ends is what the adapter tells
		go func() { _, _ = io.Copy(far, io.TeeReader(near, w)) }() //nolint:errcheck // the same
	}
}

// lasting is a question whose answer does not come, or does not end, before something
// else does. Each call of the case comes to one.
var lasting = regexp.MustCompile(`^\S+ \S+/(wait|logs|archive|events|stop|start)[? ]`)

// Write hears what Docker is asked: the library writes the head of a question at once.
func (w *way) Write(question []byte) (int, error) {
	if lasting.Match(question) {
		w.asked <- struct{}{}
	}
	return len(question), nil
}

// stands waits until each call has asked its question that lasts. One that is lost
// before says the same, and then nobody would know that the case judged less.
func (w *way) stands(t *testing.T) {
	t.Helper()
	enough := time.After(time.Minute)
	for asked := range cap(w.asked) {
		select {
		case <-w.asked:
		case <-enough:
			t.Errorf("after a minute %d of the %d calls wait for Docker", asked, cap(w.asked))
			return
		}
	}
}

// keep remembers two ends, or closes them when all was cut meanwhile.
func (w *way) keep(ends ...net.Conn) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.open = append(w.open, ends...)
	if w.gone {
		w.closeAll()
	}
	return !w.gone
}

func (w *way) cut() {
	w.listener.Close()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.gone = true
	w.closeAll()
}

func (w *way) closeAll() {
	for _, one := range w.open {
		one.Close()
	}
	w.open = nil
}
