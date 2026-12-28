// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runner

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// took is in the line that GitHub's runner writes when it has a job. It ends well also when
// GitHub wants no more of it, so its code alone does not say that it did one.
const took = "Running job:"

// told is how many of its last lines a runner is told with.
const told = 30

// watch stops a work once a runner can bring it nothing more. After one that did its job the
// work goes on, since GitHub may tell of that later.
func (p *Place) watch(work context.Context, stop context.CancelFunc, r runner) {
	state, err := p.engine.Wait(work, r.id)
	if err == nil {
		_, err = p.judged(work, r, state)
	}
	if err != nil && work.Err() == nil {
		r.stopped <- err
		stop()
	}
}

// unseen says why a work was stopped with a runner in which Close finds no fault: the engine
// may have failed whoever watched it, and answer again.
func (r runner) unseen() error {
	select {
	case err := <-r.stopped:
		return fmt.Errorf("the work was stopped with the runner %s: %w", r.name, err)
	default:
		return nil
	}
}

// stood says how a runner is, and stops it, so that what it wrote has an end.
func (p *Place) stood(ctx context.Context, r runner) (string, error) {
	state, err := p.engine.State(ctx, r.id)
	if err == nil && state.Running {
		state.Ended = time.Now() // its stop may take a while, which is not of its work
		err = p.engine.Stop(ctx, r.id)
	}
	if err != nil {
		return "", fmt.Errorf("look at the runner %s: %w", r.name, err)
	}
	return p.judged(ctx, r, state)
}

// judged says how a runner in this state did, with its last lines and no secret. One that
// ended in any way but well and after a job is an error that says the same.
func (p *Place) judged(ctx context.Context, r runner, state engine.State) (string, error) {
	how := fmt.Sprintf("the runner %s ended with %d", r.name, state.Code)
	if state.Running {
		how = fmt.Sprintf("the runner %s still ran", r.name)
	}
	how += fmt.Sprintf(" after %s", state.Ended.Sub(state.Started).Round(time.Millisecond))
	lines, job, err := p.last(ctx, r)
	if err != nil {
		return "", fmt.Errorf("%s, and what it wrote was not read: %w", how, err)
	}
	if !job {
		how += ", had no job"
	}
	if state.OutOfMemory {
		how += ", lacked memory"
	}
	if len(lines) == 0 {
		how += " and wrote nothing"
	} else {
		how += " and wrote last:\n" + strings.Join(lines, "\n")
	}
	if !state.Running && (state.Code != 0 || !job) {
		return "", errors.New(how)
	}
	return how, nil
}

// last gives the last lines of a runner that does not run, and whether it had a job.
func (p *Place) last(ctx context.Context, r runner) (lines []string, job bool, err error) {
	// It takes more than the engine keeps, or the last lines would be those that it drops.
	all := engine.Bound{Line: 4 << 10, Bytes: 2 * int(limits.Log)}
	dropped, err := p.engine.Output(ctx, r.id, time.Time{}, all, func(line []byte) {
		if len(lines) == told {
			lines = lines[1:]
		}
		lines = append(lines, r.shown(string(line)))
		job = job || strings.Contains(string(line), took)
	})
	if dropped > 0 {
		lines = append(lines, fmt.Sprintf("(%d bytes more, in lines too long to tell)", dropped))
	}
	return lines, job, err
}

// opaque is the form of a key, of a token and of each part of a credential. It is also
// the form of some long names, and those are hidden with them.
var opaque = regexp.MustCompile(`[A-Za-z0-9+/=_-]{40,}`)

// shown is a line of the runner without what may open anything.
func (r runner) shown(line string) string {
	hidden := r.credential.String()
	return opaque.ReplaceAllString(strings.ReplaceAll(line, r.credential.Reveal(), hidden), hidden)
}
