// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

func (e *Engine) State(ctx context.Context, id string) (engine.State, error) {
	return on(ctx, e, State, id, func(c *container) (engine.State, error) { return c.state, nil })
}

func (e *Engine) Wait(ctx context.Context, id string) (engine.State, error) {
	return ask(ctx, e, Wait, func(ctx context.Context) (engine.State, error) {
		c, state, err := e.look(id)
		if err != nil || !state.Running {
			return state, err
		}
		if err := c.ended(ctx); err != nil {
			return engine.State{}, err
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		return c.state, nil
	})
}

// ended waits until a container that runs does not.
func (c *container) ended(ctx context.Context) error {
	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (e *Engine) Stop(ctx context.Context, id string) error {
	_, err := ask(ctx, e, Stop, func(ctx context.Context) (none, error) {
		c, state, err := e.look(id)
		if err != nil || !state.Running {
			return none{}, err
		}
		e.stop(c)
		return none{}, c.ended(ctx)
	})
	return err
}

// stop gives a container the word to end, and its time from then on, whether
// anybody waits for it or not.
func (e *Engine) stop(c *container) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !c.state.Running || c.patience != nil {
		return
	}
	close(c.stop)
	c.patience = time.AfterFunc(c.spec.Limits.Stop, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		c.end(killed)
	})
}

func (e *Engine) Run(ctx context.Context, gateway string, program []string, input []byte, limit int) (int, []byte, int64, error) {
	type answer struct {
		code   int
		output []byte
	}
	a, err := ask(ctx, e, Run, func(ctx context.Context) (answer, error) {
		if len(program) == 0 || limit <= 0 {
			return answer{}, fmt.Errorf("run %q for %d bytes of its output: want a program and a limit", program, limit)
		}
		c, state, err := e.look(gateway)
		if err != nil {
			return answer{}, err
		}
		run := c.image.programs[program[0]]
		switch {
		case c.spec.Owner.Part != engine.PartGateway:
			return answer{}, fmt.Errorf("run %q in the container %q, which is no gateway", program[0], c.spec.Name)
		case !state.Running:
			return answer{}, fmt.Errorf("run %q in the gateway %q, which does not run", program[0], c.spec.Name)
		case run == nil:
			return answer{}, fmt.Errorf("run %q in the gateway %q, whose image has no such program", program[0], c.spec.Name)
		}
		out, ended := newStream(0), make(chan int, 1)
		e.running.Go(func() {
			defer out.end()
			code := run(c.life, c.process(program, bytes.NewReader(input), out, out))
			if c.life.Err() != nil {
				code = killed // with its gateway, whatever it says
			}
			ended <- code
		})
		output, err := io.ReadAll(out.from(ctx, time.Time{}))
		if err != nil {
			return answer{}, err
		}
		return answer{<-ended, output}, nil
	})
	kept := a.output[:min(limit, len(a.output))]
	return a.code, kept, int64(len(a.output) - len(kept)), err
}
