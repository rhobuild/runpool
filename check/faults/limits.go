// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

import "strings"

// endless is a call whose context has no limit of time any more. The call is
// given up to its last argument, which is the limit.
func endless(name, file, call, limit, test string) Fault {
	return Fault{Name: name, File: file, Old: call + limit + ")", Test: test,
		New: strings.TrimSuffix(strings.Replace(call, "context.WithTimeout(", "context.WithCancel(", 1), ", ") + ")"}
}

const (
	alone     = "context.WithTimeout(context.Background(), "
	inherited = "context.WithTimeout(ctx, "
	detached  = "context.WithTimeout(context.WithoutCancel(ctx), "
	// limited is the test of what the service waits for, and quiet that of the
	// peers of the gateway. Each case holds the exact time.
	limited = "TestWhatNeverAnswersIsGivenUp/"
	quiet   = "TestASilentPeerIsLetGo/"
	command = "TestEachCommandGivesUpOnAnEngineThatIsSilent/"
	drained = "TestDrainWindowExpiryMarksAbandonment"
)

func init() { List = append(List, limits...) }

// limits takes away limits of time, so that what each one bounds waits for ever.
var limits = []Fault{
	// The jobs.
	endless("a job outlives the time that its tier gives it",
		runtime, inherited, "remainingCeiling(b.tier, lease.CreatedAt)", "TestTheWaitInheritsWhatTheLeaseHasLeft"),
	endless("a job that outlived a restart has no end",
		reconcile, "context.WithTimeout(r.ownership.life,\n\t\t\t", "remainingCeiling(b.tier, lease.CreatedAt)",
		"TestAnAdoptedJobKeepsWhatItsTierGivesIt"),
	endless("a capsule that is not made keeps the place of its job",
		runtime, inherited, "capsulePrepTimeout", limited+"a_capsule_that_is_not_made"),
	endless("a look at a capsule waits for ever",
		runtime, inherited, "inspectTimeout", "TestAnObservationIsAlwaysBounded"),
	endless("the removal of a runner waits for GitHub for ever",
		runtime, inherited, "recoveryBudget", limited+"the_removal_of_a_runner_at_GitHub"),
	endless("the recovery of a job waits for ever",
		reconcile, "context.WithTimeout(r.ownership.life, ", "recoveryBudget", limited+"the_capsule_of_a_job_that_ended_after_a_restart"),
	endless("the recovery of a job that a crash cut waits for ever",
		reconcile, detached, "interruptedLeaseBudget", limited+"a_job_that_a_crash_cut"),
	{
		Name: "a capsule that never says what it speaks is waited for without end",
		File: capsule,
		Old:  "		if time.Now().After(deadline) {\n			if err != nil {",
		New:  "		if _ = deadline; false {\n			if err != nil {",
		Test: "TestAContainerThatNeverSaysThatItIsReadyIsGivenUp/what_it_speaks",
	},
	{
		Name: "a capsule that never says that it is ready is waited for without end",
		File: capsule,
		Old:  "		if time.Now().After(deadline) {\n			return",
		New:  "		if _ = deadline; false {\n			return",
		Test: "TestAContainerThatNeverSaysThatItIsReadyIsGivenUp/the_state_of_the_capsule",
	},
	endless("a helper that the engine does not remove keeps who asked for it",
		docker, detached, "30*time.Second", "TestAHelperThatStaysIsGivenUp"),

	{
		Name: "a refresh of the policy of the gateways has no end",
		File: sandbox,
		Old:  inherited + "budget)",
		New:  "context.WithCancel(ctx)",
		Test: "TestDiscoveringTheEnvironmentIsBounded",
	},
	{
		Name: "the engine is asked for ever which gateways there are",
		File: sandbox,
		Old:  inherited + "gatewayControlTimeout)\n	defer cancel()\n	return n.daemon.ListOwnedContainers",
		New:  "context.WithCancel(ctx)\n	defer cancel()\n	return n.daemon.ListOwnedContainers",
		Test: "TestEnumeratingGatewaysIsBounded",
	},
	{
		Name: "the engine is waited for without end to remove a gateway",
		File: sandbox,
		Old:  inherited + "gatewayControlTimeout)\n	defer cancel()\n	return n.daemon.RemoveContainer",
		New:  "context.WithCancel(ctx)\n	defer cancel()\n	return n.daemon.RemoveContainer",
		Test: "TestClosingAGatewayIsBoundedInBothSteps",
	},

	// The store and the sessions.
	{
		Name: "what a job is known to have done waits for the store for ever",
		File: leases,
		Old:  detached + "15*time.Second)\n	defer cancel()\n	return m.store.Tx(ctx, func(tx *store.Tx) error {\n		return tx.RecordEvidence",
		New:  "context.WithCancel(context.WithoutCancel(ctx))\n	defer cancel()\n	return m.store.Tx(ctx, func(tx *store.Tx) error {\n		return tx.RecordEvidence",
		Test: limited + "what_a_job_is_known_to_have_done", In: "internal/app",
	},
	{
		Name: "what was seen of the start of a job waits for the store for ever",
		File: leases,
		Old:  detached + "15*time.Second)\n	defer cancel()\n	return m.store.Tx(ctx, func(tx *store.Tx) error {\n		return tx.RecordLeaseStart",
		New:  "context.WithCancel(context.WithoutCancel(ctx))\n	defer cancel()\n	return m.store.Tx(ctx, func(tx *store.Tx) error {\n		return tx.RecordLeaseStart",
		Test: limited + "what_was_seen_of_the_start_of_a_job", In: "internal/app",
	},
	{
		Name: "the end of a lease waits for the store for ever",
		File: leases,
		Old:  detached + "30*time.Second)",
		New:  "context.WithCancel(context.WithoutCancel(ctx))",
		Test: limited + "the_end_of_a_lease", In: "internal/app",
	},
	{
		Name: "a lease whose cleanup failed waits for the store for ever",
		File: leases,
		Old:  alone + "15*time.Second)",
		New:  "context.WithCancel(context.Background())",
		Test: limited + "a_lease_whose_cleanup_failed", In: "internal/app",
	},
	endless("what a person decided waits for the store for ever",
		socket, inherited, "30*time.Second", limited+"what_a_person_decided_of_an_attempt"),
	{
		Name: "a command that says nothing keeps every other one from the program",
		File: socket,
		Old:  "	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))\n",
		Test: limited + "a_person's_command_that_asks_for_nothing",
	},
	endless("the state of an attempt waits for the store for ever",
		runtime, detached, "15*time.Second", limited+"the_state_of_an_attempt"),
	endless("the place of a job waits for the store for ever",
		runtime, alone, "15*time.Second", limited+"the_place_of_a_job_that_ended"),
	endless("the watch of the networks waits for the store for ever",
		monitor, detached, "sandboxRecordBudget", limited+"the_outcome_of_a_look_at_the_networks"),
	endless("an acknowledgement waits for the store for ever",
		delivery, "rctx, cancel := "+detached, "15*time.Second", limited+"what_an_acknowledgement_ended_with"),
	endless("the number of a scale set waits for the store for ever",
		bindings, detached, "15*time.Second", limited+"the_number_of_a_scale_set"),
	endless("a session that failed is closed for ever",
		delivery, "cctx, cancel := "+detached, "15*time.Second", limited+"the_close_of_a_session_that_failed"),
	endless("the end of the program waits for its sessions for ever",
		bindings, alone, "SessionCloseBudget", limited+"the_close_of_the_sessions_at_the_end"),
	{
		Name: "the end of the program waits for its jobs for ever",
		File: controller,
		Old:  "	case <-time.After(DrainTimeout):",
		New:  "	case <-make(chan time.Time):",
		Test: drained,
	},
	{
		Name: "the end of the program waits for ever for what it gave up on",
		File: controller,
		Old:  "	case <-time.After(LeaseStopBudget):",
		New:  "	case <-make(chan time.Time):",
		Test: drained,
	},

	// The commands, with a person or a platform at the other end.
	endless("cleanup waits for the engine for ever", cleanup, alone, "5*time.Minute", command+"cleanup"),
	endless("uninstall waits for the engine for ever", cleanup, alone, "10*time.Minute", command+"uninstall"),
	endless("gc waits for the engine for ever", "internal/command/gc.go", alone, "5*time.Minute", command+"gc"),
	endless("status waits for the engine for ever", "internal/command/status.go", alone, "30*time.Second", command+"status"),
	endless("doctor waits for the engine for ever", doctor, alone, "2*time.Minute", command+"doctor"),
	endless("healthcheck waits for the engine for ever", doctor, alone, "15*time.Second",
		command+"healthcheck_--mode_readiness"),
	endless("doctor waits for ever for the removal of the network that it tried",
		"internal/doctor/doctor.go", detached, "30*time.Second", "TestAProbeThatStaysIsGivenUp"),

	// The gateway, where a connection that stays takes the place of another one.
	{
		Name: "a question to the resolver by a datagram has no end",
		File: dns,
		Old:  "	_ = up.SetDeadline(time.Now().Add(DNSTimeout))\n	if _, err := up.Write(query)",
		New:  "	if _, err := up.Write(query)",
		Test: quiet + "a_resolver_that_takes_a_datagram",
	},
	{
		Name: "a client that asks the resolver nothing keeps its connection",
		File: dns,
		Old:  "		_ = conn.SetDeadline(time.Now().Add(DNSTimeout))\n",
		Test: quiet + "a_client_that_asks_nothing",
	},
	{
		Name: "a question to the resolver by a connection has no end",
		File: dns,
		Old:  "		_ = up.SetDeadline(time.Now().Add(DNSTimeout))\n		if err := writeDNSMessage(up, query)",
		New:  "		if err := writeDNSMessage(up, query)",
		Test: quiet + "a_resolver_that_takes_a_query",
	},
	endless("the address of a name is waited for without end",
		proxy, inherited, "DNSTimeout", quiet+"a_resolver_that_is_asked_for_a_name"),
	endless("a server that takes no connection is waited for without end",
		proxy, inherited, "DialTimeout", quiet+"a_server_that_takes_no_connection"),
	{
		Name: "a tunnel that carries nothing stays",
		File: proxy,
		Old:  "			_ = src.SetReadDeadline(time.Now().Add(poll))\n",
		Test: quiet + "the_two_ends_of_a_tunnel",
	},
	{
		Name: "a tunnel whose end takes nothing stays",
		File: proxy,
		Old:  "				_ = dst.SetWriteDeadline(time.Now().Add(idle))\n",
		Test: quiet + "an_end_of_a_tunnel_that_takes_nothing",
	},
	{
		Name: "a tunnel whose server does not take the first words stays",
		File: proxy,
		Old:  "		_ = upstream.SetWriteDeadline(time.Now().Add(TunnelIdleTimeout))\n",
		Test: quiet + "a_server_that_does_not_take_the_first_words",
	},
	{
		Name: "a server that does not answer is waited for without end",
		File: proxy,
		Old:  "		ResponseHeaderTimeout:  60 * time.Second,\n",
		Test: quiet + "a_server_that_does_not_answer",
	},
	{
		Name: "a server that begins no TLS is waited for without end",
		File: proxy,
		Old:  "		TLSHandshakeTimeout:    15 * time.Second,\n",
		Test: quiet + "a_server_that_begins_no_TLS",
	},
	{
		Name: "a body is not kept for the server to say whether it takes it",
		File: proxy,
		Old:  "		ExpectContinueTimeout:  5 * time.Second,\n",
		Test: quiet + "a_server_that_does_not_say_whether_it_takes_a_body",
	},
	{
		Name: "the connection to a server that is asked nothing more stays",
		File: proxy,
		Old:  "		IdleConnTimeout:        90 * time.Second,\n",
		Test: quiet + "a_server_that_is_asked_nothing_more",
	},
	{
		Name: "a client that says nothing keeps its connection",
		File: proxy,
		Old:  "		ReadHeaderTimeout: ReadHeaderTimeout,\n",
		Test: quiet + "a_client_that_says_nothing",
	},
	{
		Name: "a client that has its answer keeps its connection",
		File: proxy,
		Old:  "		IdleTimeout:       IdleTimeout,\n",
		Test: quiet + "a_client_that_has_its_answer",
	},
}
