// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
	"testing/fstest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// Program is what a container runs. It is ordinary Go, so the same one can be
// compiled into an image of a real engine. Its context ends when the container
// is ended.
type Program func(ctx context.Context, p Process) (code int)

// Process is what a program finds around it.
type Process struct {
	Arguments   []string // without the name of the program
	In          io.Reader
	Out, Errors io.Writer
	Files       fs.FS           // from the root: here, those that were copied
	Stop        <-chan struct{} // closed by the word to end
	Container   io.Writer       // the output of the program that the container started with
}

// killed is the code of a program that did not end by itself.
const killed = 137

// container is what an object of that kind has beside it.
type container struct {
	spec     engine.Container
	image    *picture
	on       []string // the IDs of its networks
	files    fstest.MapFS
	state    engine.State
	in, out  *stream
	stop     chan struct{} // closed by the word to end
	done     chan struct{} // closed when it does not run any more
	life     context.Context
	kill     context.CancelFunc
	patience *time.Timer // from the word to end
}

func (e *Engine) Create(ctx context.Context, c engine.Container) (string, error) {
	return ask(ctx, e, Create, func(context.Context) (string, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		if c.Network == "" {
			return e.create(c)
		}
		on := e.find(engine.KindNetwork, c.Network)
		switch {
		case on == nil:
			return "", fmt.Errorf("make the container %q on the network %s: %w", c.Name, engine.ShortID(c.Network), engine.ErrNotFound)
		case on.Owner != c.NetworkOwner():
			return "", fmt.Errorf("make the container %q on the network %q of %+v: %w", c.Name, on.Name, on.Owner, engine.ErrForeignResource)
		}
		return e.create(c, c.Network)
	})
}

// create makes a container on some networks.
func (e *Engine) create(c engine.Container, on ...string) (id string, err error) {
	if err := c.Check(); err != nil {
		return "", err
	}
	from := e.imageOf(c.Image)
	switch {
	case c.Rights == engine.RightsJob && !slices.Contains(e.facts.Walls, c.Wall):
		return "", fmt.Errorf("make the container %q: this machine has no wall %q", c.Name, c.Wall)
	case c.Limits.Processors > e.facts.Processors:
		return "", fmt.Errorf("make the container %q: it asks for more processors than this machine has", c.Name)
	case from == nil:
		return "", fmt.Errorf("make the container %q of the image %s: %w", c.Name, c.Image, engine.ErrNotFound)
	}
	for _, name := range c.Volumes {
		if name != "" && e.find(engine.KindVolume, name) == nil {
			return "", fmt.Errorf("make the container %q with the volume %q: %w", c.Name, name, engine.ErrNotFound)
		}
	}
	made, err := e.put(engine.KindContainer, c.Name, c.Owner.Labels())
	if err != nil {
		return "", err
	}
	made.container = &container{
		spec: c, image: from, on: on, files: fstest.MapFS{}, in: newStream(0), out: newStream(c.Limits.Log),
		stop: make(chan struct{}), done: make(chan struct{}),
	}
	work := engine.Owner{Instance: c.Owner.Instance, Part: engine.PartWork, Runner: c.Owner.Runner}
	for _, name := range c.Volumes {
		if name == "" {
			own, err := e.put(engine.KindVolume, e.next(), work.Labels())
			if err != nil {
				return "", err
			}
			own.with = made.ID
		}
	}
	e.made = append(e.made, c)
	return made.ID, nil
}

func (e *Engine) containerOf(id string) (*container, error) {
	if o := e.find(engine.KindContainer, id); o != nil {
		return o.container, nil
	}
	return nil, fmt.Errorf("the container %s: %w", engine.ShortID(id), engine.ErrNotFound)
}

func (e *Engine) Start(ctx context.Context, id string) error {
	_, err := on(ctx, e, Start, id, func(c *container) (none, error) { return none{}, e.start(c) })
	return err
}

func (e *Engine) start(c *container) error {
	program := c.image.programs[c.spec.Program[0]]
	switch {
	case program == nil:
		return fmt.Errorf("start the container %q: its image has no program %q", c.spec.Name, c.spec.Program[0])
	case c.state.Running:
		return nil
	case !c.state.Started.IsZero():
		return fmt.Errorf("start the container %q, which ended already", c.spec.Name)
	case !c.spec.Input:
		c.in.end()
	}
	for _, network := range c.on { // it may have gone since the container was made
		if e.find(engine.KindNetwork, network) == nil {
			return fmt.Errorf("start the container %q on the network %s: %w", c.spec.Name, engine.ShortID(network), engine.ErrNotFound)
		}
	}
	c.life, c.kill = context.WithCancel(e.life)
	c.state = engine.State{Running: true, Started: time.Now()}
	e.running.Go(func() {
		code := program(c.life, c.process(c.spec.Program, c.in.from(c.life, time.Time{}), c.out, aside{c.out}))
		e.mu.Lock()
		defer e.mu.Unlock()
		c.end(code)
	})
	return nil
}

func (c *container) process(program []string, in io.Reader, out, errs io.Writer) Process {
	return Process{Arguments: program[1:], In: in, Out: out, Errors: errs, Files: c.files, Stop: c.stop, Container: c.out}
}

// end is how a container ends, by itself or not. The first one counts.
func (c *container) end(code int) {
	if !c.state.Running {
		return
	}
	c.state.Running, c.state.Code, c.state.Ended = false, code, time.Now()
	if c.patience != nil {
		c.patience.Stop()
	}
	c.kill()
	c.out.end()
	close(c.done)
}

func (e *Engine) Input(ctx context.Context, id, line string) error {
	_, err := on(ctx, e, Input, id, func(c *container) (none, error) {
		if strings.Contains(line, "\n") || !c.spec.Input || !c.state.Running {
			return none{}, fmt.Errorf("write to the container %q: want one line, and a container that takes it and runs", c.spec.Name)
		}
		// A second line is lost, and an engine does not say so.
		if _, err := io.WriteString(c.in, line+"\n"); err != nil && !errors.Is(err, io.ErrClosedPipe) {
			return none{}, err
		}
		c.in.end()
		return none{}, nil
	})
	return err
}

func (e *Engine) Output(ctx context.Context, id string, since time.Time, b engine.Bound, each func(line []byte)) (int64, error) {
	return ask(ctx, e, Output, func(ctx context.Context) (int64, error) {
		c, state, err := e.look(id)
		if err != nil {
			return 0, err
		}
		if state.Started.IsZero() {
			return 0, fmt.Errorf("read what the container %q writes, which has not started", c.spec.Name)
		}
		var from io.Reader = c.out.from(ctx, since)
		if ctx.Value(endless) != nil {
			from = drip{ctx}
		}
		return engine.Lines(from, b, each)
	})
}

// look gives a container and how it is now.
func (e *Engine) look(id string) (*container, engine.State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.containerOf(id)
	if err != nil {
		return nil, engine.State{}, err
	}
	return c, c.state, nil
}
