// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// frame is how Docker writes what a container says, with the stream that it is of.
func frame(of stdcopy.StdType, text string) string {
	head := [8]byte{byte(of)}
	binary.BigEndian.PutUint32(head[4:], uint32(len(text)))
	return string(head[:]) + text
}

func drain(in io.Reader, _ wire) { _, _ = io.Copy(io.Discard, in) }

// hears is what a program is given, to the end of its input. When that has not
// come after an hour, it is the error of a connection that is over.
func hears(in io.Reader, to wire) string {
	defer time.AfterFunc(time.Hour, func() { to.Close() }).Stop()
	text, err := io.ReadAll(in)
	if err != nil {
		return err.Error()
	}
	return string(text)
}

func TestOneLineIsWrittenToAContainer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, heard := withOne(t, engine.PartCapsule, runs), make(chan string, 1)
		s.other = func(in io.Reader, to wire) { heard <- hears(in, to) }
		if err := s.wired(t).Input(t.Context(), "it", "the order"); err != nil {
			t.Fatal(err)
		}
		if got := <-heard; got != "the order\n" {
			t.Errorf("it heard %q", got)
		}
		if want := []string{"POST containers/it/attach?stdin=1&stream=1"}; !slices.Equal(s.changes, want) {
			t.Errorf("it asked for %q; want %q", s.changes, want)
		}
	})
}

// TestALineNeedsWhoTakesIt: Docker says yes to each of these, and loses it.
func TestALineNeedsWhoTakesIt(t *testing.T) {
	for says, c := range map[string]struct {
		state container.State
		takes bool
		line  string
	}{
		"does not run": {created, true, "one"}, "takes none": {runs, false, "one"}, "more than one line": {runs, true, "one\ntwo"},
	} {
		s := withOne(t, engine.PartCapsule, c.state)
		s.containers[0].Config.OpenStdin, s.other = c.takes, drain
		if err := s.wired(t).Input(t.Context(), "it", c.line); err == nil || !strings.Contains(err.Error(), says) || len(s.changes) > 0 {
			t.Errorf("got %v, by %q; want an error that says %q", err, s.changes, says)
		}
	}
}

// TestAnInputThatNobodyTakesIsGivenUp after its own time, and sooner when its
// context ends.
func TestAnInputThatNobodyTakesIsGivenUp(t *testing.T) {
	for name, c := range map[string]struct {
		silent bool // Docker does not even hand the connection over
		leaves time.Duration
		after  time.Duration
	}{
		"nobody answers":                    {true, time.Hour, 10 * time.Second},
		"nobody reads":                      {false, time.Hour, 10 * time.Second},
		"nobody answers, and he had enough": {true, time.Second, time.Second},
		"nobody reads, and he had enough":   {false, time.Second, time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, reads := withOne(t, engine.PartCapsule, runs), make(chan struct{})
				defer time.AfterFunc(2*time.Hour, func() { close(reads) }).Stop() // so that one that waits for him ends as well
				s.other = func(io.Reader, wire) {
					select {
					case <-reads:
					case <-t.Context().Done():
					}
				}
				e := wired(t, func(number int, conn wire) error {
					if number == 2 && c.silent {
						go drain(conn, conn)
						return nil
					}
					go s.serve(conn, false)
					return nil
				})
				ctx, leave := context.WithTimeout(t.Context(), c.leaves)
				defer leave()
				began := time.Now()
				err := e.Input(ctx, "it", "a line")
				if waited := time.Since(began); err == nil || waited != c.after {
					t.Errorf("after %s it gave %v; want an error after %s", waited, err, c.after)
				}
				if left := c.leaves == c.after; errors.Is(err, context.DeadlineExceeded) != left || errors.Is(err, engine.ErrUnavailable) {
					t.Errorf("got %v; want the error of its context: %v", err, left)
				}
			})
		})
	}
}

// TestAFloodIsReadWithItsLimit, of the standard output alone, from its moment on.
func TestAFloodIsReadWithItsLimit(t *testing.T) {
	s := withOne(t, engine.PartCapsule, over)
	s.says = strings.NewReader(frame(stdcopy.Stdout, "one\ntw") + frame(stdcopy.Stderr, "aside\n") + frame(stdcopy.Stdout, "o\n"+strings.Repeat("flood\n", 100)))
	var heard []string
	dropped, err := engineOf(t, s.answer).Output(t.Context(), "it", at(t, made), engine.Bound{Line: 8, Bytes: 14}, func(line []byte) { heard = append(heard, string(line)) })
	if want := []string{"one", "two", "flood"}; err != nil || !slices.Equal(heard, want) || dropped != 99*6 {
		t.Errorf("heard %q, dropped %d, %v; want %q", heard, dropped, err, want)
	}
}

func TestAReadWithNoLimitIsAnError(t *testing.T) {
	s := withOne(t, engine.PartCapsule, over)
	s.says = strings.NewReader(frame(stdcopy.Stdout, "one\n"))
	if _, err := engineOf(t, s.answer).Output(t.Context(), "it", time.Time{}, engine.Bound{Line: 8}, func([]byte) {}); err == nil {
		t.Error("it gave no error")
	}
}

// TestALogIsAskedForAsItIsWritten, until the container ends.
func TestALogIsAskedForAsItIsWritten(t *testing.T) {
	for since, want := range map[time.Time]string{{}: "follow=1&stdout=1", at(t, made): "follow=1&since=1796119200.123456789&stdout=1"} {
		s := withOne(t, engine.PartCapsule, over)
		s.says = new(bytes.Buffer)
		if _, err := engineOf(t, s.answer).Output(t.Context(), "it", since, engine.Bound{Line: 1, Bytes: 1}, func([]byte) {}); err != nil || s.query != want {
			t.Errorf("it asked for %q, %v; want %q", s.query, err, want)
		}
	}
}

// TestWhatDockerCannotReadIsAnError: it says so among what a container writes, and
// ends in good order.
func TestWhatDockerCannotReadIsAnError(t *testing.T) {
	text, calls := frame(stdcopy.Stdout, "a line\n")+frame(stdcopy.Systemerr, "no space"), steps()
	for _, name := range []string{"Output", "Run"} {
		t.Run(name, func(t *testing.T) {
			s := calls[name].on(t)
			s.says = strings.NewReader(text)
			s.other = func(in io.Reader, to wire) {
				drain(in, to)
				_, _ = io.WriteString(to, text)
				s.ends(0)
			}
			if err := calls[name].call(t.Context(), s.wired(t)); err == nil || !strings.Contains(err.Error(), "no space") {
				t.Errorf("got %v", err)
			}
		})
	}
}

// TestAProgramOfAGatewayIsAnswered with its code and the first of what it writes,
// on either stream.
func TestAProgramOfAGatewayIsAnswered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, heard := withOne(t, engine.PartGateway, runs), ""
		s.other = func(in io.Reader, to wire) {
			heard = hears(in, to)
			_, _ = io.WriteString(to, frame(stdcopy.Stdout, "abc")+frame(stdcopy.Stderr, "defgh"))
			s.ends(137)
		}
		code, output, dropped, err := s.wired(t).Run(t.Context(), "it", []string{"/rules", "-"}, []byte("the rules"), 5)
		if err != nil || code != 137 || string(output) != "abcde" || dropped != 3 || heard != "the rules" {
			t.Errorf("it heard %q and gave %d, %q, %d, %v", heard, code, output, dropped, err)
		}
		asked := s.program.asked
		if !slices.Equal(asked.Cmd, []string{"/rules", "-"}) || !asked.AttachStdin || !asked.AttachStdout || !asked.AttachStderr || asked.Tty || asked.Privileged {
			t.Errorf("it was asked for as %+v", asked)
		}
	})
}

// TestAProgramThatReadsNothingIsAnswered at once, whatever it was given: what it
// says is heard while its input waits.
func TestAProgramThatReadsNothingIsAnswered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := withOne(t, engine.PartGateway, runs)
		s.other = func(_ io.Reader, to wire) {
			defer time.AfterFunc(time.Hour, func() { to.Close() }).Stop() // so that one that is not heard ends as well
			_, _ = io.WriteString(to, frame(stdcopy.Stdout, "no"))
			s.ends(1)
		}
		began := time.Now()
		code, output, _, err := s.wired(t).Run(t.Context(), "it", []string{"/rules"}, make([]byte, 1<<20), 5)
		if waited := time.Since(began); err != nil || code != 1 || string(output) != "no" || waited != 0 {
			t.Errorf("after %s it gave %d, %q, %v", waited, code, output, err)
		}
	})
}

// TestAProgramIsLeftWhenItsContextEnds, also while it runs.
func TestAProgramIsLeftWhenItsContextEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, ended := withOne(t, engine.PartGateway, runs), make(chan struct{})
		s.other = func(io.Reader, wire) { <-ended }
		e := s.wired(t)
		leaves(t, sync.OnceFunc(func() { close(ended) }), func(ctx context.Context) error {
			_, _, _, err := e.Run(ctx, "it", []string{"/rules"}, nil, 1)
			return err
		})
	})
}

// TestAProgramThatMayRunYetHasNoCode: when Docker stops, what the program writes
// ends in good order too.
func TestAProgramThatMayRunYetHasNoCode(t *testing.T) {
	s := withOne(t, engine.PartGateway, runs)
	s.other = func(io.Reader, wire) {}
	if code, _, _, err := s.wired(t).Run(t.Context(), "it", []string{"/rules"}, nil, 1); !errors.Is(err, engine.ErrUnavailable) {
		t.Errorf("it gave %d, %v", code, err)
	}
}

// TestAProgramThatDockerForgotIsNoGatewayThatIsNotThere: it answers so once the
// gateway ended or it began again itself.
func TestAProgramThatDockerForgotIsNoGatewayThatIsNotThere(t *testing.T) {
	for _, question := range []string{"start", "json"} {
		s := withOne(t, engine.PartGateway, runs)
		s.other = drain
		s.refuses = func(r *http.Request) int {
			if strings.HasSuffix(r.URL.Path, "/exec/program/"+question) {
				drain(r.Body, wire{}) // the library writes all of it before it reads
				return http.StatusNotFound
			}
			return 0
		}
		_, _, _, err := s.wired(t).Run(t.Context(), "it", []string{"/rules"}, nil, 1)
		if !errors.Is(err, engine.ErrUnavailable) || errors.Is(err, engine.ErrNotFound) {
			t.Errorf("at %q it gave %v", question, err)
		}
	}
}

// TestOnlyAGatewayRunsAProgram, with a limit to what it says, and Docker is asked
// for nothing else.
func TestOnlyAGatewayRunsAProgram(t *testing.T) {
	for name, c := range map[string]struct {
		part    engine.Part
		state   container.State
		program []string
		limit   int
	}{
		"a capsule":               {engine.PartCapsule, runs, []string{"/rules"}, 1},
		"a gateway that ended":    {engine.PartGateway, over, []string{"/rules"}, 1},
		"a program with no name":  {engine.PartGateway, runs, nil, 1},
		"a program with no limit": {engine.PartGateway, runs, []string{"/rules"}, 0},
	} {
		s := withOne(t, c.part, c.state)
		s.other = func(io.Reader, wire) { s.ends(0) }
		if _, _, _, err := s.wired(t).Run(t.Context(), "it", c.program, nil, c.limit); err == nil || len(s.changes) > 0 {
			t.Errorf("%s: got %v, by %q", name, err, s.changes)
		}
	}
}
