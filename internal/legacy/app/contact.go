// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package app

import (
	"context"
	"time"

	"github.com/rhobuild/runpool/v2/internal/legacy/store"
)

// contactHeartbeat is the longest a recorded reach may go unrefreshed
// while nothing about it changes. What the record answers is "how long
// has this been so", so a state that persists is written on a heartbeat
// rather than on every observation of it — the loop's own pace is the
// broker's long poll, but a broker that answers at once would otherwise
// turn a reporting field into a write per iteration, on a database whose
// single connection every lease transition also needs.
const contactHeartbeat = 15 * time.Second

// recordProviderContact marks this binding as reaching its provider.
//
// Failing to record it is not worth interrupting serving for: the record
// exists so an operator can see a binding that reaches nothing, and a
// binding that cannot write is one whose store is already reporting for
// itself.
func (s *bindingSupervisor) recordProviderContact(ctx context.Context, b *binding) {
	// Cancelled on the way out of a shutdown, where a store write would
	// fail for that reason alone and say nothing about the provider.
	if ctx.Err() != nil {
		return
	}
	now := time.Now()
	// A transition is always written; a state that has not changed waits
	// out the heartbeat. Recovering from a failure is a transition, which
	// is why the failure path clears the pacing rather than leaving a
	// recovery to wait.
	if b.reaching && now.Sub(b.lastContactWrite) < contactHeartbeat {
		return
	}
	if err := s.store.Tx(ctx, func(tx *store.Tx) error {
		return tx.RecordProviderContact(b.bindingID, now)
	}); err != nil {
		s.log.Warn("cannot record provider contact", "binding", b.key, "error", err)
		return
	}
	b.lastContactWrite = now
	b.reaching = true
}

// recordProviderFailure records what this binding currently cannot do
// with its provider.
//
// A failure is written whenever it is new or different, and otherwise on
// the same heartbeat as a success: what an operator needs is what is
// wrong and how long it has been wrong, and neither answer improves by
// rewriting the same sentence on every poll.
func (s *bindingSupervisor) recordProviderFailure(ctx context.Context, b *binding, cause error) {
	if ctx.Err() != nil {
		return
	}
	now, reason := time.Now(), cause.Error()
	if b.reaching || reason != b.lastFailure || now.Sub(b.lastContactWrite) >= contactHeartbeat {
		if err := s.store.Tx(ctx, func(tx *store.Tx) error {
			return tx.RecordProviderFailure(b.bindingID, now, reason)
		}); err != nil {
			s.log.Warn("cannot record provider failure", "binding", b.key, "error", err)
			return
		}
		b.lastContactWrite = now
	}
	b.reaching = false
	b.lastFailure = reason
}

// firstOf keeps the first moment of a run of like events: the second and
// later ones are the same episode, and its age is what decides whether it
// is still ordinary.
func firstOf(existing, now time.Time) time.Time {
	if existing.IsZero() {
		return now
	}
	return existing
}
