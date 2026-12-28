// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package witness

import (
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// callersAtOnce is how many are read at the same time. The port is open to the networks of the
// machine for as long as the witness listens, and strangers may come to it.
const callersAtOnce = 64

var errCrowd = fmt.Errorf("more than %d callers came at once, and some were turned away", callersAtOnce)

// ears read what comes to the sockets, one number from each caller, and note it.
type ears struct {
	sockets sockets
	numbers *numbers
	reading sync.WaitGroup

	mu      sync.Mutex
	callers map[net.Conn]struct{} // who is being read
	hungUp  bool                  // nobody is read any more
	missed  error                 // the first reason for which a number may have come and is not noted
}

func hear(s sockets, n *numbers) *ears {
	e := &ears{sockets: s, numbers: n, callers: map[net.Conn]struct{}{}}
	for _, one := range s.streams {
		e.reading.Go(func() { e.hearCallers(one) })
	}
	for _, one := range s.datagrams {
		e.reading.Go(func() { e.hearDatagrams(one) })
	}
	return e
}

func (e *ears) hearCallers(by net.Listener) {
	for {
		caller, err := by.Accept()
		if err != nil {
			e.miss(err)
			return
		}
		if !e.take(caller) {
			caller.Close()
			continue
		}
		e.reading.Go(func() {
			e.hearCaller(caller)
			e.leave(caller)
		})
	}
}

// take says whether a caller is read. From here on he is waited for.
func (e *ears) take(caller net.Conn) bool {
	e.mu.Lock()
	crowd := len(e.callers) == callersAtOnce
	taken := !crowd && !e.hungUp
	if taken {
		e.callers[caller] = struct{}{}
	}
	e.mu.Unlock()
	if crowd {
		e.miss(errCrowd)
	}
	return taken
}

// leave makes room and then hangs up, since who learns that he was let go may call again at once.
// He is told nothing.
func (e *ears) leave(caller net.Conn) {
	e.mu.Lock()
	delete(e.callers, caller)
	e.mu.Unlock()
	caller.Close()
}

// hearCaller reads one number. Who gives less, or nothing in his time, gave none.
func (e *ears) hearCaller(caller net.Conn) {
	if err := caller.SetReadDeadline(time.Now().Add(callTime)); err != nil {
		e.miss(err)
		return
	}
	number := make([]byte, numberSize)
	if _, err := io.ReadFull(caller, number); err == nil {
		e.numbers.note(number)
	}
}

func (e *ears) hearDatagrams(by datagrams) {
	text := make([]byte, numberSize+1) // so that a longer one is seen to be no number
	beside := make([]byte, 64)
	for {
		size, sizeBeside, _, _, err := by.ReadMsgUDPAddrPort(text, beside)
		if err != nil {
			e.miss(err)
			return
		}
		e.miss(lost(beside[:sizeBeside]))
		e.numbers.note(text[:size])
	}
}

// miss keeps why a number may be lost. That a socket is closed is no reason, since nobody but
// the witness closes it.
func (e *ears) miss(why error) {
	if why == nil || errors.Is(why, net.ErrClosed) {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.missed == nil {
		e.missed = why
	}
}

// hangUp ends whoever is still being read, and takes nobody else.
func (e *ears) hangUp() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.hungUp = true
	for caller := range e.callers {
		caller.Close()
	}
}

// end closes the sockets, waits for who is being read, and gives what was missed.
func (e *ears) end() error {
	e.sockets.close()
	e.reading.Wait()
	return e.missed
}
