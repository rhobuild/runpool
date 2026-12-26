// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// Copy leaves the owners that the tar names. Docker itself refuses a root that is
// read only. A tar that can be closed is closed whatever comes of it, so whoever
// writes its other end never waits for ever.
func (e *Engine) Copy(ctx context.Context, id string, plainTar io.Reader) error {
	if open, ok := plainTar.(io.Closer); ok {
		defer open.Close()
	}
	found, err := e.object(ctx, engine.KindContainer, id)
	if err == nil && !found.State.Started.IsZero() {
		err = errors.New("it started already")
	}
	if err == nil {
		err = e.send(ctx, id, plainTar)
	}
	if err != nil {
		return fmt.Errorf("copy into the container %s: %w", engine.ShortID(id), err)
	}
	return nil
}

// unread is why a tar could not be read, which says nothing of Docker.
type unread struct{ error }

// send gives a tar to Docker by a pipe that ends with the context. The library of
// Go waits for whoever reads what it sends, also once nobody wants it any more.
func (e *Engine) send(ctx context.Context, id string, plainTar io.Reader) error {
	files, w := io.Pipe()
	defer context.AfterFunc(ctx, func() { files.Close() })()
	go func() {
		_, err := io.Copy(w, plainTar)
		if err != nil {
			err = unread{err}
		}
		w.CloseWithError(err)
	}()
	_, err := e.cli.CopyToContainer(ctx, id, client.CopyToContainerOptions{DestinationPath: "/", Content: files})
	if why := new(unread); errors.As(err, why) {
		return why.error
	}
	return ofObject(ctx, err)
}

// Start looks first, since Docker starts one that ended as often as it is asked.
func (e *Engine) Start(ctx context.Context, id string) error {
	found, err := e.object(ctx, engine.KindContainer, id)
	switch {
	case err != nil:
	case found.State.Running:
		return nil
	case !found.State.Started.IsZero():
		err = errors.New("it ended already")
	default:
		_, err = e.cli.ContainerStart(ctx, id, client.ContainerStartOptions{})
		err = ofObject(ctx, err)
	}
	if err != nil {
		return fmt.Errorf("start the container %s: %w", engine.ShortID(id), err)
	}
	return nil
}

func (e *Engine) State(ctx context.Context, id string) (engine.State, error) {
	found, err := e.object(ctx, engine.KindContainer, id)
	return found.State, err
}

func (e *Engine) Wait(ctx context.Context, id string) (engine.State, error) {
	waiting := e.cli.ContainerWait(ctx, id, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})
	select {
	case <-waiting.Result:
	case err := <-waiting.Error:
		if errors.Is(err, io.EOF) { // an answer with nothing in it
			err = fmt.Errorf("%w: it ended its answer", engine.ErrUnavailable)
		}
		return engine.State{}, fmt.Errorf("wait for the container %s: %w", engine.ShortID(id), ofObject(ctx, err))
	}
	return e.ended(ctx, id)
}

// ended gives the state of a container of which Docker has no more to tell. It
// may be Docker that ended, and then the container runs or nobody knows.
func (e *Engine) ended(ctx context.Context, id string) (engine.State, error) {
	state, err := e.State(ctx, id)
	if err == nil && state.Running {
		return engine.State{}, fmt.Errorf("%w: it tells no more of the container %s, which runs", engine.ErrUnavailable, engine.ShortID(id))
	}
	return state, err
}

// Stop needs no more than one question: Docker has the time that the container was
// made with, goes on when nobody waits, and answers once it does not run.
func (e *Engine) Stop(ctx context.Context, id string) error {
	if _, err := e.cli.ContainerStop(ctx, id, client.ContainerStopOptions{}); err != nil {
		return fmt.Errorf("stop the container %s: %w", engine.ShortID(id), ofObject(ctx, err))
	}
	return nil
}
