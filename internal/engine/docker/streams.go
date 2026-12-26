// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// inputTime is how long Docker has to take the line of a container.
const inputTime = 10 * time.Second

// Input goes away once the line is written. Docker keeps that connection until the
// container ends and never says whether anybody read, so there is nothing to wait
// for. It takes a line also for a container that has no input, and loses it.
func (e *Engine) Input(ctx context.Context, id, line string) error {
	found, err := e.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	switch one := found.Container; {
	case err != nil:
		err = ofObject(ctx, err)
	case strings.Contains(line, "\n"):
		err = errors.New("it is more than one line")
	case one.Config == nil || !one.Config.OpenStdin:
		err = errors.New("the container takes none")
	case one.State == nil || !one.State.Running:
		err = errors.New("the container does not run")
	default:
		err = e.write(ctx, id, line+"\n")
	}
	if err != nil {
		return fmt.Errorf("give a line to the container %s: %w", engine.ShortID(id), err)
	}
	return nil
}

func (e *Engine) write(ctx context.Context, id, text string) error {
	limited, done := context.WithTimeout(ctx, inputTime)
	defer done()
	attached, err := e.cli.ContainerAttach(limited, id, client.ContainerAttachOptions{Stream: true, Stdin: true})
	if err == nil {
		defer attached.Close()
		defer context.AfterFunc(limited, attached.Close)() // nothing else looks at a context from here on
		_, err = io.WriteString(attached.Conn, text)
	}
	if err != nil && limited.Err() != nil && ctx.Err() == nil {
		return fmt.Errorf("nobody took it in %s", inputTime)
	}
	return ofObject(ctx, err)
}

// Output asks for the state at the end, since the log of a container ends in good
// order also when Docker does.
func (e *Engine) Output(ctx context.Context, id string, since time.Time, b engine.Bound, each func(line []byte)) (dropped int64, err error) {
	found, err := e.object(ctx, engine.KindContainer, id)
	if err == nil && found.State.Started.IsZero() {
		err = errors.New("it has not started")
	}
	if err == nil {
		dropped, err = e.log(ctx, id, since, b, each)
	}
	if err == nil {
		_, err = e.ended(ctx, id)
	}
	if err != nil {
		return dropped, fmt.Errorf("read the output of the container %s: %w", engine.ShortID(id), err)
	}
	return dropped, nil
}

func (e *Engine) log(ctx context.Context, id string, since time.Time, b engine.Bound, each func(line []byte)) (dropped int64, err error) {
	asked := client.ContainerLogsOptions{ShowStdout: true, Follow: true}
	if !since.IsZero() {
		asked.Since = since.Format(time.RFC3339Nano)
	}
	log, err := e.cli.ContainerLogs(ctx, id, asked)
	if err != nil {
		return 0, ofObject(ctx, err)
	}
	defer log.Close()
	out, w := io.Pipe()
	defer out.Close()
	go func() {
		_, err := stdcopy.StdCopy(w, io.Discard, log)
		w.CloseWithError(err)
	}()
	dropped, err = engine.Lines(out, b, each)
	return dropped, ofObject(ctx, err)
}

func (e *Engine) Run(ctx context.Context, gateway string, program []string, input []byte, limit int) (code int, output []byte, dropped int64, err error) {
	if len(program) == 0 || limit <= 0 {
		return 0, nil, 0, fmt.Errorf("run %q for %d bytes of its output: want a program and a limit", program, limit)
	}
	found, err := e.object(ctx, engine.KindContainer, gateway)
	switch {
	case err != nil:
	case found.Owner.Part != engine.PartGateway:
		err = errors.New("it is no gateway")
	case !found.State.Running:
		err = errors.New("it does not run")
	}
	written := head{limit: limit}
	if err == nil {
		code, err = e.run(ctx, gateway, program, input, &written)
		err = ofObject(ctx, err)
	}
	if err != nil {
		return 0, nil, 0, fmt.Errorf("run %q in the container %s: %w", program[0], engine.ShortID(gateway), err)
	}
	return code, written.kept, written.dropped, nil
}

func (e *Engine) run(ctx context.Context, gateway string, program []string, input []byte, output io.Writer) (code int, err error) {
	made, err := e.cli.ExecCreate(ctx, gateway, client.ExecCreateOptions{Cmd: program, AttachStdin: true, AttachStdout: true, AttachStderr: true})
	if err != nil {
		return 0, err
	}
	attached, err := e.cli.ExecAttach(ctx, made.ID, client.ExecAttachOptions{})
	if err != nil {
		return 0, ofProgram(err)
	}
	defer attached.Close()
	defer context.AfterFunc(ctx, attached.Close)()
	go func() { // a program may write more than anybody holds before it reads, or read nothing
		if _, err := attached.Conn.Write(input); err == nil {
			attached.CloseWrite()
		}
	}()
	if _, err := stdcopy.StdCopy(output, output, attached.Reader); err != nil {
		return 0, err
	}
	ended, err := e.cli.ExecInspect(ctx, made.ID, client.ExecInspectOptions{})
	if err == nil && ended.Running {
		err = fmt.Errorf("%w: it tells no more of the program, which runs", engine.ErrUnavailable)
	}
	return ended.ExitCode, ofProgram(err)
}

// head keeps the first bytes that are written to it, and counts the others.
type head struct {
	limit   int
	kept    []byte
	dropped int64
}

func (h *head) Write(some []byte) (int, error) {
	fits := min(len(some), h.limit-len(h.kept))
	h.kept = append(h.kept, some[:fits]...)
	h.dropped += int64(len(some) - fits)
	return len(some), nil
}
