// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// What a question makes, in the order in which it is removed: a set may have the
// jobs of a run and has its runners, and a group has sets.
const (
	aRun = iota
	aRunner
	aSet
	aGroup
	kinds
)

// again is how long what GitHub would not remove waits for its next time.
const again = 5 * time.Second

// owe writes down how to remove what was just made. It is known by its number,
// and nothing is ever removed by a name, which somebody else may have given. So
// what GitHub made stays when its answer was lost.
func (p *Place) owe(kind int, remove func(context.Context) error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.owed[kind] = append(p.owed[kind], remove)
}

// Clear removes all that was made here, and tries again what is refused until
// its context ends, and then gives why GitHub refused. That context cannot be the
// one of the questions, which has ended when there is most to remove. It may be
// called after each question, so that the next one finds nothing here.
func (p *Place) Clear(ctx context.Context) error {
	for {
		err := p.sweep(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(again):
		}
	}
}

func (p *Place) sweep(ctx context.Context) error {
	var refused []error
	for kind := range p.owed {
		p.mu.Lock()
		all := p.owed[kind]
		p.owed[kind] = nil
		p.mu.Unlock()
		for _, remove := range all {
			if err := remove(ctx); err != nil {
				refused = append(refused, err)
				p.owe(kind, remove)
			}
		}
	}
	return errors.Join(refused...)
}

// unlessGone is the error of a removal, unless there was nothing to remove.
func unlessGone(err error) error {
	if errors.Is(err, scaleset.NotFoundError) || rest.Answered(err, http.StatusNotFound) {
		return nil
	}
	return err
}
