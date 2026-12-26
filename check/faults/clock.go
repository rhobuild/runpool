// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

func init() { List = append(List, clock...) }

// clock is what goes wrong with something that takes time while it does. Its
// tests hold the exact moment, or wait for what happens and for no time at all.
var clock = []Fault{
	{
		Name: "a transfer that was cut looks whole to the job",
		File: proxy,
		Old:  "			panic(http.ErrAbortHandler)\n",
		New:  "			return\n",
		Test: "TestARevokedTransferDoesNotReachTheCapsuleLookingWhole",
	},
	{
		Name: "a transfer goes on to an address that the policy no longer allows",
		File: proxy,
		Old:  "				stop()\n				return\n",
		New:  "				return\n",
		Test: "TestARevokedDestinationEndsALiveTransfer",
	},
	{
		Name: "a request that has no connection yet is cancelled",
		File: proxy,
		Old:  "remote != nil && !r.destinationAllowed(*remote)",
		New:  "remote == nil || !r.destinationAllowed(*remote)",
		Test: "TestATransferWithoutAConnectionIsNotCancelled",
	},
	{
		Name: "a busy tunnel goes on to an address that the policy no longer allows",
		File: proxy,
		Old:  "				if !stillAllowed() {\n					break\n				}\n",
		New:  "				_ = stillAllowed()\n",
		Test: "TestARevokedDestinationEndsALiveTunnel",
	},
	{
		Name: "a long download is cut because the job says nothing meanwhile",
		File: proxy,
		Old:  "if clock.idleFor() < idle",
		New:  "if clock.sinceStart() < idle",
		Test: "TestAOneWayTransferOutlivesTheIdleBound",
	},
	{
		Name: "a tunnel whose server is gone keeps its place",
		File: proxy,
		Old:  "		_ = src.Close()\n		_ = dst.Close()\n",
		New:  "		_ = src.Close()\n",
		Test: "TestADeadTunnelReleasesItsSlotAtOnce",
	},
	{
		Name: "a server that was reset is taken for one that has said everything",
		File: proxy,
		Old:  "			case errors.Is(err, io.EOF):\n",
		New:  "			default:\n",
		Test: "TestADeadTunnelReleasesItsSlotAtOnce",
	},
	{
		Name: "a correction of the clock of the computer ends a tunnel",
		File: proxy,
		Old:  "return &tunnelClock{start: time.Now()}",
		New:  "return &tunnelClock{start: time.Now().Round(0)}",
		Test: "TestTheTunnelClockIsMonotonic",
	},
	{
		Name: "the gateways take a new policy one after the other",
		File: sandbox,
		Old:  "slots := make(chan struct{}, gatewayFanout)",
		New:  "slots := make(chan struct{}, 1)",
		Test: "TestARefreshPaysItsExecBoundsInParallel",
	},
	{
		Name: "a stop waits for a launch that the refresh of the policy waits for",
		File: sandbox,
		Old: `	case <-ctx.Done():
		// Whoever holds it is a launch`,
		New: `	case <-context.WithoutCancel(ctx).Done():
		// Whoever holds it is a launch`,
		Test: "TestARefreshGivesUpWhenItsCallerIsDone",
	},
	{
		Name: "a launch is confirmed while the policy that it had is being replaced",
		File: sandbox,
		Old: `	case n.state.refreshing <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-n.state.refreshing }()

	inForce :=`,
		New: `	case n.state.refreshing <- struct{}{}:
		defer func() { <-n.state.refreshing }()
	default:
	}

	inForce :=`,
		Test: "TestAConfirmationWaitsForAPassThatHasNotRecordedYet",
	},
	{
		Name: "a command in a container that does not answer has no end",
		File: "internal/engine/docker/exec.go",
		Old:  "			attach.Close()\n",
		Test: "TestCloseOnDoneClosesTheConnection",
	},
	{
		Name: "an outage counts as time that GitHub held a session",
		File: delivery,
		Old:  "					b.conflictSince = time.Time{}\n					s.log.Error(\"cannot open a message session",
		New:  "					s.log.Error(\"cannot open a message session",
		Test: "TestAnUnrelatedOutageDoesNotAgeTheConflict",
	},
	{
		Name: "the sessions are closed one after the other",
		File: bindings,
		Old:  "		go func(b *binding) {\n			defer closes.Done()",
		New:  "		func(b *binding) {\n			defer closes.Done()",
		Test: "TestSessionsCloseTogether",
	},
	{
		Name: "a stop waits for a daemon that does not answer a removal",
		File: reconcile,
		Old:  "r.executor.recoverCapsuleFailure(ctx, b, lease.ID, assignment.NoObservation)",
		New:  "r.executor.recoverCapsuleFailure(context.WithoutCancel(ctx), b, lease.ID, assignment.NoObservation)",
		Test: "TestTheReconcilerStopsRecoveringWhenTheShutdownBegins",
	},
	{
		Name: "a capsule that has exited is waited for until the limit",
		File: capsule,
		Old:  "serr == nil && state.Status != engine.StatusRunning {",
		New:  "serr != nil && state.Status != engine.StatusRunning {",
		Test: "TestAwaitStateStopsWhenTheContainerHasExited",
	},
}
