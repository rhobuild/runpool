// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// Silence is how long a capsule says nothing of a job at most while its runner has one. It says so as
// the job begins, and then each minute.
const Silence = 70 * time.Second

// Busy says whether the runner of a capsule that runs has a job, by what the capsule says. It has none
// when the capsule is heard to say that it is ready, and then nothing of a job for a while, which is
// Silence unless it was heard for that long already. An engine that was late with that word may be late
// with the next ones too, so the while is never shorter than that. When some of what the capsule said may
// be lost nobody knows, and that is an error.
func (m Maker) Busy(ctx context.Context, id string, silence time.Duration) (bool, error) {
	listening, leave := context.WithCancel(ctx)
	defer leave()
	var busy bool
	var lost error
	said := m.listen(listening, id, theCapsule, false, Tell{
		Busy:    func() { busy = true; leave() },
		Trouble: func(err error) { lost = cmp.Or(lost, err) },
	})
	asked := time.Now()
	soon, late := context.WithTimeoutCause(listening, Silence, fmt.Errorf("it did not say in %s that it is ready", Silence))
	defer late()
	_, unready := said.ready(soon)
	if unready == nil || soon.Err() == nil { // It spoke, and one that failed ends by itself.
		select {
		case <-time.After(max(silence, time.Since(asked))):
		case <-listening.Done():
		case <-said.ended:
		}
	}
	leave()
	_, err := said.end() // Nobody tells either of the two any more.
	switch {
	case busy:
		return true, nil
	case err == nil, errors.Is(err, engine.ErrNotFound): // It has ended.
		return false, nil
	case ctx.Err() != nil:
		return false, context.Cause(ctx)
	case lost != nil:
		return false, lost
	case unready != nil:
		return false, fmt.Errorf("%s: %w", theCapsule, unready)
	}
	// An engine that went silent after that word has given no error by now.
	answered, slow := context.WithTimeoutCause(ctx, findTime, fmt.Errorf("the engine did not answer in %s", findTime))
	defer slow()
	_, err = m.Engine.State(answered, id)
	return false, err
}
