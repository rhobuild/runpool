// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// The limits of the relay. A question over UDP is no longer than what
// resolvers announce that they take, and over TCP its length has two bytes.
const (
	maxDatagram  = 4096
	maxStream    = 65535
	maxQuestions = 64
	answerTime   = 10 * time.Second
)

// relay carries questions of names, as whole bytes, from the job's network to
// one resolver. It reads nothing in them, so no question can mislead it.
type relay struct {
	// resolver is where every question goes.
	resolver string
	// places holds one token for each question under way, over both forms.
	places chan struct{}
	// wait is how long whoever asks and the resolver may each take over one question.
	wait time.Duration
}

// newRelay makes a relay to a resolver.
func newRelay(resolver string) *relay {
	return &relay{resolver: resolver, places: make(chan struct{}, maxQuestions), wait: answerTime}
}

// serve answers on both listeners until one of them ends, and then ends the
// other: a relay that serves half of the questions is not up. Both are closed
// when it gives its answer.
func (r *relay) serve(ctx context.Context, datagrams net.PacketConn, streams net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	closed := make(chan struct{})
	context.AfterFunc(ctx, func() {
		defer close(closed)
		_ = datagrams.Close() // Closing is how a listener is told to end.
		_ = streams.Close()
	})
	ended := make(chan error, 2)
	go func() { ended <- fmt.Errorf("the relay over UDP ended: %w", r.datagrams(ctx, datagrams)) }()
	go func() { ended <- fmt.Errorf("the relay over TCP ended: %w", r.streams(ctx, streams)) }()
	first := <-ended
	cancel()
	<-ended  //nolint:errcheck // it was told to end, and why is in the first one
	<-closed // whoever listens hears of the end before the port is free
	return first
}

func (r *relay) datagrams(ctx context.Context, listener net.PacketConn) error {
	// One byte more than the limit tells a question that is too long.
	buffer := make([]byte, maxDatagram+1)
	for {
		size, from, err := listener.ReadFrom(buffer)
		if err != nil {
			return err
		}
		if size > maxDatagram || !r.enter() {
			continue
		}
		question := append([]byte(nil), buffer[:size]...)
		go func() {
			defer r.leave()
			answer, err := r.askDatagram(ctx, question)
			if err != nil {
				return // The one who asked asks again: UDP promises nothing.
			}
			_, _ = listener.WriteTo(answer, from) //nolint:errcheck // the one who asked asks again
		}()
	}
}

func (r *relay) askDatagram(ctx context.Context, question []byte) ([]byte, error) {
	up, err := r.dial(ctx, "udp")
	if err != nil {
		return nil, err
	}
	defer func() { _ = up.Close() }() // Nothing is left unwritten in it.
	if _, err := up.Write(question); err != nil {
		return nil, err
	}
	answer := make([]byte, maxStream)
	size, err := up.Read(answer)
	return answer[:size], err
}

func (r *relay) streams(ctx context.Context, listener net.Listener) error {
	for {
		down, err := listener.Accept()
		if err != nil {
			return err
		}
		if !r.enter() {
			_ = down.Close() // The one who asked sees the end and asks again.
			continue
		}
		go func() {
			defer r.leave()
			defer func() { _ = down.Close() }() // The answer was written or was not.
			_ = r.carry(ctx, down)              //nolint:errcheck // its end is all that the one who asked may see
		}()
	}
}

// carry takes the questions of one connection, one after the other, each with
// its own limit of time.
func (r *relay) carry(ctx context.Context, down net.Conn) error {
	for {
		if err := down.SetDeadline(time.Now().Add(r.wait)); err != nil {
			return err
		}
		question, err := message(down)
		if err != nil {
			return err
		}
		answer, err := r.askStream(ctx, question)
		if err != nil {
			return err
		}
		if _, err := down.Write(answer); err != nil {
			return err
		}
	}
}

func (r *relay) askStream(ctx context.Context, question []byte) ([]byte, error) {
	up, err := r.dial(ctx, "tcp")
	if err != nil {
		return nil, err
	}
	defer func() { _ = up.Close() }() // The whole answer was read or it was not.
	if _, err := up.Write(question); err != nil {
		return nil, err
	}
	return message(up)
}

// message reads one message with its two bytes of length, and gives back
// both.
func message(from io.Reader) ([]byte, error) {
	var length [2]byte
	if _, err := io.ReadFull(from, length[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint16(length[:])
	if size == 0 {
		return nil, errors.New("an empty message")
	}
	whole := make([]byte, 2+int(size))
	copy(whole, length[:])
	_, err := io.ReadFull(from, whole[2:])
	return whole, err
}

func (r *relay) dial(ctx context.Context, network string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: r.wait}
	up, err := dialer.DialContext(ctx, network, r.resolver)
	if err != nil {
		return nil, err
	}
	if err := up.SetDeadline(time.Now().Add(r.wait)); err != nil {
		_ = up.Close() // It was never used.
		return nil, err
	}
	return up, nil
}

// enter takes a place if there is one. No question waits for a place: what
// waits would hold memory for whoever asks most.
func (r *relay) enter() bool {
	select {
	case r.places <- struct{}{}:
		return true
	default:
		return false
	}
}

func (r *relay) leave() { <-r.places }
