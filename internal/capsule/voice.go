// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

const (
	// again is how long an engine that did not answer is left before it is asked once more.
	again = time.Second
	// lastWords is how long the log of a container that ended may take to end too.
	lastWords = 10 * time.Second
)

// ErrUnready is of a capsule that says itself why it takes no job. That may be of what the job is given,
// of its image or of the machine. After any other error nobody heard a reason of it.
var ErrUnready = errors.New("the capsule is not ready")

// ErrLacks is of a capsule that says what a job needs and its image has not. It is the one fault that
// is the same on any machine: a Docker or a runner that fails there may be of a slow one, of its
// kernel or of its disk, and what they say does not tell which.
var ErrLacks = errors.New("its image has not all that a job needs")

// The two that speak, as they are named in what is told.
const (
	theCapsule = "the capsule"
	theGateway = "the gateway"
)

// heard is how much is read of what a container says.
var heard = engine.Bound{Line: protocol.MaxLine, Bytes: protocol.MaxHeard, Every: protocol.HeardIn}

// voice is what one container says until it ends.
type voice struct {
	id, name string
	first    chan protocol.Word // what it says before it takes anything: ready, or why not
	ended    chan struct{}      // closed once it says nothing more, and last is known
	last     *last
}

// last is how a container ended, or why nobody knows.
type last struct {
	state engine.State
	err   error
	why   string // what a gateway said of its end
}

// end waits until a container has ended.
func (v voice) end() (engine.State, error) {
	<-v.ended
	return v.last.state, v.last.err
}

// gone says how a container ended that should be there, and nothing while it is.
func (v voice) gone() error {
	select {
	case <-v.ended:
	default:
		return nil
	}
	switch {
	case v.last.err != nil:
		return v.last.err
	case v.last.why != "":
		return fmt.Errorf("%s ended with %d: %s", v.name, v.last.state.Code, v.last.why)
	}
	return fmt.Errorf("%s ended with %d", v.name, v.last.state.Code)
}

// ready waits for the word that a container is ready, or gives why it is not, with the word that says so
// if it said one.
func (v voice) ready(ctx context.Context) (protocol.Word, error) {
	select {
	case w := <-v.first:
		return isReady(w)
	case <-ctx.Done():
		return protocol.Word{}, context.Cause(ctx)
	case <-v.ended:
	}
	select {
	case w := <-v.first: // It said that it is ready, or why not, and then it ended.
		return isReady(w)
	default:
	}
	if v.last.err != nil {
		return protocol.Word{}, v.last.err
	}
	return protocol.Word{}, fmt.Errorf("it ended with %d and never said that it is ready", v.last.state.Code)
}

func isReady(w protocol.Word) (protocol.Word, error) {
	if w.Word == protocol.Lacks {
		return w, fmt.Errorf("%w: %s", ErrLacks, strings.Join(w.Names, ", "))
	}
	if w.Word != protocol.Ready {
		return w, errors.New(w.Why)
	}
	return w, nil
}

// listen reads what a container says, from its own start, until it ends. An engine that
// goes away ends nothing: it is asked again, from the start too, since a word that was said
// meanwhile would be lost. begun says that a job may speak there already.
func (m Maker) listen(ctx context.Context, id, name string, begun bool, tell Tell) voice {
	v := voice{id: id, name: name, first: make(chan protocol.Word, 1), ended: make(chan struct{}), last: new(last)}
	word := func(w protocol.Word) {
		if w.Word == protocol.Busy {
			tell.Busy()
			return
		}
		select {
		case v.first <- w:
		default: // The same one, in a log that is read again.
		}
	}
	ear := protocol.NewEar(begun, word, func(r protocol.Remark) { tell.Trouble(fmt.Errorf("%s: %s", name, r)) })
	line := func(line []byte) {
		// No job is in a gateway, so what it says of its end is its own at any moment.
		if w, err := protocol.Hear(line); err == nil && w.Word == protocol.Failed && name == theGateway {
			v.last.why = w.Why
			word(w)
			return
		}
		ear.Line(line)
	}
	go func() {
		defer close(v.ended)
		v.last.state, v.last.err = m.follow(ctx, id, name, line, tell)
	}()
	return v
}

// follow gives how a container ended, once all that it said was read.
func (m Maker) follow(ctx context.Context, id, name string, line func([]byte), tell Tell) (engine.State, error) {
	told := map[string]bool{} // each trouble once, and not each second
	trouble := func(err error) {
		if !told[err.Error()] {
			told[err.Error()] = true
			tell.Trouble(fmt.Errorf("%s: %w", name, err))
		}
	}
	for unread := false; ; {
		dropped, err := m.output(ctx, id, line)
		if dropped > 0 {
			trouble(errors.New("it said more than is read, and some of it nobody heard"))
		}
		if err == nil {
			var state engine.State
			if state, err = m.Engine.Wait(ctx, id); err == nil {
				return state, nil
			}
		}
		// It may have ended all the same. Its last words may say why, so they are asked for twice.
		state, lost := m.Engine.State(ctx, id)
		ended := lost == nil && !state.Running && !state.Started.IsZero()
		switch {
		case ended && unread:
			return state, nil
		case errors.Is(lost, engine.ErrNotFound):
			return engine.State{}, fmt.Errorf("%s: %w", name, lost)
		case ctx.Err() == nil:
			trouble(err)
		}
		unread = ended
		if err := pause(ctx, again); err != nil {
			return engine.State{}, fmt.Errorf("%s: %w", name, err)
		}
	}
}

// output reads what a container says until it ends, and no longer than lastWords after
// that: the end of a job is told although its log has none.
func (m Maker) output(ctx context.Context, id string, line func([]byte)) (dropped int64, err error) {
	ctx, leave := context.WithCancelCause(ctx)
	defer leave(nil)
	go func() {
		for {
			if _, err := m.Engine.Wait(ctx, id); err == nil || errors.Is(err, engine.ErrNotFound) {
				break
			}
			if pause(ctx, again) != nil {
				return
			}
		}
		if pause(ctx, lastWords) == nil {
			leave(fmt.Errorf("it ended, and what it said did not in %s", lastWords))
		}
	}()
	dropped, err = m.Engine.Output(ctx, id, time.Time{}, heard, line)
	if err != nil && ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	return dropped, err
}

// pause waits, and gives why when the context ends first.
func pause(ctx context.Context, long time.Duration) error {
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-time.After(long):
		return nil
	}
}
