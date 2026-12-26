// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// onePort listens for both forms on one port, as a resolver does. Another program
// may have the port for one form alone, and then the next one is tried.
func onePort(t *testing.T) (net.PacketConn, net.Listener) {
	t.Helper()
	var taken error
	for range 100 {
		streams, err := new(net.ListenConfig).Listen(t.Context(), "tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		datagrams, err := new(net.ListenConfig).ListenPacket(t.Context(), "udp4", streams.Addr().String())
		if err == nil {
			return datagrams, streams
		}
		taken = errors.Join(err, streams.Close())
	}
	t.Fatalf("no port is free for both forms: %v", taken)
	return nil, nil
}

// echo is a resolver that gives each question back with one byte before it.
func echo(t *testing.T) string {
	t.Helper()
	datagrams, streams := onePort(t)
	t.Cleanup(func() { _, _ = streams.Close(), datagrams.Close() }) // They were only a stand.
	go func() {
		buffer := make([]byte, maxStream)
		for {
			size, from, err := datagrams.ReadFrom(buffer)
			if err != nil {
				return
			}
			_, _ = datagrams.WriteTo(append([]byte("!"), buffer[:size]...), from) //nolint:errcheck // a test that gets no answer fails
		}
	}()
	go func() {
		for {
			line, err := streams.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = line.Close() }() // The one who asked reads one answer.
				if question, err := message(line); err == nil {
					_, _ = line.Write(framed(append([]byte("!"), question[2:]...))) //nolint:errcheck // a test that gets no answer fails
				}
			}()
		}
	}()
	return streams.Addr().String()
}

func framed(text []byte) []byte {
	return append([]byte{byte(len(text) >> 8), byte(len(text))}, text...)
}

// starts gives the address of a relay that it starts.
func starts(t *testing.T, resolver string) (address string) {
	t.Helper()
	datagrams, streams := onePort(t)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() { _ = newRelay(resolver).serve(ctx, datagrams, streams) }() //nolint:errcheck // the context ends it
	return streams.Addr().String()
}

func dial(t *testing.T, network, address string) net.Conn {
	t.Helper()
	line, err := new(net.Dialer).DialContext(t.Context(), network, address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = line.Close() }) // Nothing is left in it.
	return line
}

func TestQuestionsAndAnswersPassWhole(t *testing.T) {
	address := starts(t, echo(t))
	long := bytes.Repeat([]byte("q"), maxDatagram)

	datagram := dial(t, "udp4", address)
	if _, err := datagram.Write(long); err != nil {
		t.Fatal(err)
	}
	answer := make([]byte, maxStream)
	size, err := datagram.Read(answer)
	if err != nil || !bytes.Equal(answer[:size], append([]byte("!"), long...)) {
		t.Errorf("%d bytes came back, %v", size, err)
	}

	stream := dial(t, "tcp4", address)
	for _, question := range []string{"the first", "the second"} {
		if _, err := stream.Write(framed([]byte(question))); err != nil {
			t.Fatal(err)
		}
		got, err := message(stream)
		if err != nil || string(got[2:]) != "!"+question {
			t.Errorf("%q came back, %v", got, err)
		}
	}
}

// one is a listener that hears one question of some size and then ends.
type one struct {
	net.PacketConn
	size int
}

func (o *one) ReadFrom(buffer []byte) (int, net.Addr, error) {
	size := min(o.size, len(buffer))
	if o.size = 0; size == 0 {
		return 0, nil, io.EOF
	}
	return size, nil, nil
}

func TestAQuestionThatIsTooLongIsNotCarried(t *testing.T) {
	// A resolver that never answers holds the place of whoever asks it.
	silent, err := new(net.ListenConfig).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = silent.Close() }) // It was only a stand.
	for size, taken := range map[int]int{maxDatagram: 1, maxDatagram + 1: 0} {
		r := newRelay(silent.LocalAddr().String())
		if err := r.datagrams(t.Context(), &one{size: size}); !errors.Is(err, io.EOF) {
			t.Fatal(err)
		}
		if len(r.places) != taken {
			t.Errorf("a question of %d bytes took %d places", size, len(r.places))
		}
	}
}

// closing is a listener that hears nothing. Its end is known at once, and a second
// later it is closed: one of the system does the same, in less time.
type closing struct {
	net.PacketConn
	told   chan struct{}
	once   sync.Once
	closed atomic.Bool
}

// lose ends it from outside.
func (c *closing) lose() { c.once.Do(func() { close(c.told) }) }

func (c *closing) Close() error {
	c.lose()
	<-time.After(time.Second)
	c.closed.Store(true)
	return nil
}

func (c *closing) Accept() (net.Conn, error) {
	<-c.told
	return nil, net.ErrClosed
}

func (c *closing) ReadFrom([]byte) (int, net.Addr, error) {
	<-c.told
	return 0, nil, net.ErrClosed
}

func (c *closing) Addr() net.Addr { return nil }

func TestTheRelayEndsWhole(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		datagrams, streams := &closing{told: make(chan struct{})}, &closing{told: make(chan struct{})}
		ctx, end := context.WithTimeout(t.Context(), time.Minute)
		defer end()
		if err := newRelay("").serve(ctx, datagrams, streams); !errors.Is(err, net.ErrClosed) {
			t.Errorf("it ended with %v", err)
		}
		if !datagrams.closed.Load() || !streams.closed.Load() {
			t.Error("it ended, and something still listens")
		}
	})
}

func TestQuestionsHaveALimit(t *testing.T) {
	r := newRelay("")
	for range maxQuestions {
		if !r.enter() {
			t.Fatal("there is no place before the limit")
		}
	}
	if r.enter() {
		t.Error("there is a place over the limit")
	}
	if r.leave(); !r.enter() {
		t.Error("a place that was left is not free")
	}
}

func TestNobodyWaitsForAPlace(t *testing.T) {
	streams, err := new(net.ListenConfig).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := newRelay(echo(t))
	for r.enter() {
	}
	ended := make(chan error, 1)
	go func() { ended <- r.streams(t.Context(), streams) }()
	line := dial(t, "tcp4", streams.Addr().String())
	_, _ = line.Write(framed([]byte("one more"))) //nolint:errcheck // the relay may have closed it already
	if got, err := message(line); err == nil {
		t.Errorf("a question over the limit is answered with %q", got)
	}
	if err := streams.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-ended; !errors.Is(err, net.ErrClosed) {
		t.Errorf("the relay ended with %v", err)
	}
}

func TestWhoSaysNothingIsLetGo(t *testing.T) {
	for name, said := range map[string][]byte{"nothing": nil, "half a question": {0, 9, 'q'}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				down, asker := net.Pipe()
				defer func() { _ = asker.Close() }() // The relay is gone already.
				ended := make(chan error, 1)
				began := time.Now()
				go func() { ended <- newRelay("").carry(t.Context(), down) }()
				if len(said) > 0 {
					if _, err := asker.Write(said); err != nil {
						t.Fatal(err)
					}
				}
				if err := <-ended; err == nil || time.Since(began) != answerTime {
					t.Errorf("it ended after %s with %v", time.Since(began), err)
				}
			})
		})
	}
}

func FuzzMessage(f *testing.F) {
	f.Add([]byte{0, 1, 'q'})
	f.Add([]byte{0, 0})
	f.Add([]byte{255, 255, 'q'})
	f.Fuzz(func(t *testing.T, text []byte) {
		from := bytes.NewReader(text)
		got, err := message(from)
		if err != nil {
			return
		}
		rest, err := io.ReadAll(from)
		if err != nil || !bytes.Equal(append(got, rest...), text) || len(got) < 3 {
			t.Errorf("%q was read out of %q, %v", got, text, err)
		}
	})
}
