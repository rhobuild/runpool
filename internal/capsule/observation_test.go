package capsule

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/assignment"
	"github.com/rhobuild/runpool/v2/internal/capsule/protocol"
	"github.com/rhobuild/runpool/v2/internal/engine"
)

// TestClassifySupervisorStateSeparatesAbortFromExit is the job-loss guard.
// `aborted` and `failed` both mean the supervisor stopped early, but only one
// of them means the runner had the job. Reading an abort as an exit records
// exit_observed, which disposes the attempt as completed and never requeues
// it — a job GitHub handed over, that never ran, and that nobody retries.
func TestClassifySupervisorStateSeparatesAbortFromExit(t *testing.T) {
	// The keys are raw strings on purpose: they are the on-disk vocabulary
	// the supervisor writes and this reads, and spelling them through the
	// constants would pin nothing -- edit StateWaiting's value and an
	// assertion using it drifts along and stays green. Do not "clean these
	// up" into constants; the literal is the guard.
	for state, want := range map[protocol.State]assignment.ExecutionObservation{
		"booting":  assignment.ObservedCreated,
		"waiting":  assignment.ObservedCreated,
		"starting": assignment.ObservedUnavailable,
		"running":  assignment.ObservedRunning,
		"aborted:start authorized but no credential": assignment.ObservedCreated,
		"aborted:prepare volatile runner config":     assignment.ObservedCreated,
		"exited:0":                                   assignment.ObservedExited,
		"exited:1":                                   assignment.ObservedExited,
		"failed:runner killed after drain timeout":   assignment.ObservedExited,
	} {
		got, err := classifySupervisorState(state)
		if err != nil {
			t.Errorf("state %q: %v", state, err)
			continue
		}
		if got != want {
			t.Errorf("state %q classified %q; want %q", state, got, want)
		}
	}
}

// An unknown state refuses to guess rather than settling the attempt on an
// assumption: the whole point of the observation is that it is observed.
func TestClassifySupervisorStateRefusesToGuess(t *testing.T) {
	for _, state := range []protocol.State{"", "wat", "exited", "aborted", "done:0"} {
		got, err := classifySupervisorState(state)
		if err == nil {
			t.Errorf("state %q classified %q; want an error", state, got)
		}
		if got != assignment.ObservedUnavailable {
			t.Errorf("state %q = %q; want unavailable", state, got)
		}
	}
}

// TestClassifySupervisorExitSeparatesAbortFromExit is the job-loss guard at
// the only place it can still be applied. A stopped capsule cannot be
// asked anything — exec needs a running container and the control surface
// is tmpfs — so the state file that distinguishes an abort is already gone
// when the controller looks. The reserved exit code is what survives.
func TestClassifySupervisorExitSeparatesAbortFromExit(t *testing.T) {
	if got := ClassifyExit(SupervisorAbortedExitCode); got != assignment.ObservedCreated {
		t.Errorf("the reserved abort code classified %q; want an unstarted runtime", got)
	}
	// Every other code means the runner owned the job, a failed job
	// included: that is an execution outcome, not an unstarted runtime.
	for _, code := range []int{0, 1, 2, 78, 80, 125, 137, 255, -1} {
		if got := ClassifyExit(code); got != assignment.ObservedExited {
			t.Errorf("exit code %d classified %q; want an execution outcome", code, got)
		}
	}
}

// TestClassifyContainerStateNeverAsksAStoppedCapsule is the shape of the
// defect this replaced: an exited container short-circuited to
// assignment.ObservedExited before the supervisor was ever consulted, so an abort
// could not be seen no matter what vocabulary the supervisor used. The
// daemon's own facts have to carry that distinction, because a stopped
// container cannot be asked.
func TestClassifyContainerStateNeverAsksAStoppedCapsule(t *testing.T) {
	for _, tc := range []struct {
		status        engine.ContainerStatus
		exit          int
		want          assignment.ExecutionObservation
		askSupervisor bool
	}{
		{engine.StatusCreated, 0, assignment.ObservedNeverStarted, false},
		{engine.StatusRunning, 0, assignment.ObservedUnavailable, true},
		{engine.StatusPaused, 0, assignment.ObservedUnavailable, true},
		{engine.StatusRestarting, 0, assignment.ObservedUnavailable, true},
		{engine.StatusExited, 0, assignment.ObservedExited, false},
		{engine.StatusExited, 1, assignment.ObservedExited, false},
		{engine.StatusExited, SupervisorAbortedExitCode, assignment.ObservedCreated, false},
		{engine.StatusDead, SupervisorAbortedExitCode, assignment.ObservedCreated, false},
	} {
		got, ask, err := classifyContainerState("c1", engine.ContainerState{Status: tc.status, ExitCode: tc.exit})
		if err != nil {
			t.Errorf("status %q exit %d: %v", tc.status, tc.exit, err)
			continue
		}
		if ask != tc.askSupervisor {
			t.Errorf("status %q: askSupervisor = %v; want %v", tc.status, ask, tc.askSupervisor)
		}
		if !tc.askSupervisor && got != tc.want {
			t.Errorf("status %q exit %d classified %q; want %q", tc.status, tc.exit, got, tc.want)
		}
	}

	// An unknown status refuses to guess rather than settling an attempt.
	if _, ask, err := classifyContainerState("c1", engine.ContainerState{Status: "removing"}); err == nil || ask {
		t.Error("an unrecognised status must be an error, not a supervisor query")
	}
}

// TestAwaitStateGivesUpOnEveryTerminalState: a container that has
// reached a state it can never leave is done being polled.
//
// The reason a supervisor writes beside a terminal state is the only
// account of what went wrong, and it dies with the container. Treating
// one as "not the state I wanted, keep asking" spends the whole
// readiness deadline and then reports a timeout — the operator gets
// "did not reach waiting in 90s" instead of "dockerd did not become
// ready in time", and the wait is burned as well as the reason.
func TestAwaitStateGivesUpOnEveryTerminalState(t *testing.T) {
	const want = protocol.StateWaiting
	for name, tc := range map[string]struct {
		code     int
		out      string
		execErr  error
		wantDone bool
		wantErr  string // substring; empty means done with no error, or not done
	}{
		"the wanted state":          {0, string(want), nil, true, ""},
		"trailing newline":          {0, string(want) + "\n", nil, true, ""},
		"still booting":             {0, string(protocol.StateBooting), nil, false, ""},
		"aborted before the runner": {0, protocol.AbortedPrefix + " dockerd did not become ready in time", nil, true, "dockerd did not become ready"},
		"failed after the runner":   {0, protocol.FailedPrefix + " runner exploded", nil, true, "runner exploded"},
		"already exited":            {0, protocol.ExitedPrefix + "0", nil, true, "exited:0"},
		"the exec could not run":    {0, "", errors.New("daemon unreachable"), false, ""},
		"the exec reported failure": {1, "no such file", nil, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			done, err := stateVerdict(want, tc.code, tc.out, tc.execErr)
			if done != tc.wantDone {
				t.Fatalf("done = %v, want %v (err %v)", done, tc.wantDone, err)
			}
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.wantErr == "":
				return
			case err == nil:
				t.Fatalf("no error; want one containing %q", tc.wantErr)
			case !strings.Contains(err.Error(), tc.wantErr):
				t.Errorf("error = %q, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

// TestOnlyWaitingProvesTheRunnerNeverStarted: the launcher requeues an
// assignment on exactly one answer, so no other state may reach it.
//
// `starting` is the near miss. It sits between an authorization landing
// and fork/exec returning, and for that stretch the capsule genuinely
// cannot say whether the job was handed over. Classifying it with
// `waiting` reads "not yet" as "never", and the assignment is served a
// second time while the first capsule starts its runner.
func TestOnlyWaitingProvesTheRunnerNeverStarted(t *testing.T) {
	requeues := map[protocol.State]bool{}
	for _, state := range []protocol.State{
		protocol.StateBooting, protocol.StateWaiting, protocol.StateStarting,
		protocol.StateRunning, protocol.State(protocol.AbortedPrefix + "no credential"),
		protocol.State(protocol.ExitedPrefix + "0"), protocol.State(protocol.FailedPrefix + "drained"),
	} {
		obs, err := classifySupervisorState(state)
		if err != nil {
			t.Fatalf("state %q: %v", state, err)
		}
		requeues[state] = obs == assignment.ObservedCreated
	}
	if requeues[protocol.StateStarting] {
		t.Error("a capsule that has accepted a start authorization is classified as one that " +
			"never started; the assignment is requeued while the runner is being forked")
	}
	for _, proves := range []protocol.State{protocol.StateBooting, protocol.StateWaiting,
		protocol.State(protocol.AbortedPrefix + "no credential")} {
		if !requeues[proves] {
			t.Errorf("state %q no longer requeues; a job that was never handed over is left "+
				"for a person or settled as though it ran", proves)
		}
	}
}

// TestTheDaemonsAccountIsNotTheCapsulesOwn: both say the runner never
// had the job, and they are not the same fact.
//
// A container the daemon has never started is the host daemon's own
// word, and the workload has no socket to it. Everything else that says
// "never started" is the capsule speaking about itself — the state it
// writes, the status it exits with — and the workload holds the socket
// of the daemon inside that capsule. Anything weighing one account
// against another needs to be able to tell them apart, and one value
// for both makes that impossible.
func TestTheDaemonsAccountIsNotTheCapsulesOwn(t *testing.T) {
	daemon, _, err := classifyContainerState("c1", engine.ContainerState{Status: engine.StatusCreated})
	if err != nil {
		t.Fatal(err)
	}
	fromExit := ClassifyExit(SupervisorAbortedExitCode)
	fromState, err := classifySupervisorState(protocol.AbortedPrefix + "no credential")
	if err != nil {
		t.Fatal(err)
	}

	if fromExit != fromState {
		t.Errorf("the capsule's two ways of saying it never started differ: %q and %q",
			fromExit, fromState)
	}
	if daemon == fromState {
		t.Errorf("the daemon's account and the capsule's are both %q; nothing downstream can "+
			"weigh one against the other, and the one the workload can write is the one that "+
			"would win", daemon)
	}
}

// TestAwaitStateStopsWhenTheContainerHasExited: the terminal states above
// are only readable while the container is up, and a supervisor writes
// one and then exits. That leaves the state file readable for an instant,
// which a half-second poll can miss.
//
// An exec into a container that is gone always fails, and a failed exec
// is "keep asking" — so a supervisor that aborted was polled for the
// whole readiness deadline and then reported as a timeout. On a
// misconfigured host that is ninety seconds per launch, and the operator
// is told the container did not reach a state rather than that it exited
// and with what code.
func TestAwaitStateStopsWhenTheContainerHasExited(t *testing.T) {
	d := &fakeDaemon{
		exec: func(string, []string) (int, string, error) {
			return 0, "", errors.New("container is not running")
		},
		status: func(string) (engine.ContainerState, error) {
			return engine.ContainerState{Status: engine.StatusExited, ExitCode: SupervisorAbortedExitCode}, nil
		},
	}
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		err := (&Launcher{dock: d}).awaitState(t.Context(), "capsule-1", protocol.StateWaiting)
		if err == nil {
			t.Fatal("a container that had already exited was reported as still becoming ready")
		}
		if !strings.Contains(err.Error(), strconv.Itoa(SupervisorAbortedExitCode)) {
			t.Errorf("error = %q; it has to name the exit code, which is the whole of what the container left behind", err)
		}
		if elapsed := time.Since(start); elapsed != 0 {
			t.Errorf("the wait took %s; a container the daemon says is gone is not polled to the deadline", elapsed)
		}
	})
}

// TestAReadinessWaitOnADeadContainerSaysWhy is the sibling of
// TestACapsuleThatDiedSaysWhy, and exists because it was missing.
//
// awaitState backs every readiness wait -- the capsule's own and the
// gateway's -- so it is at least as likely a place to meet a container
// that died as the protocol read is. The two diagnose the same shape of
// failure through the same helper, and only one of them was covered:
// reverting the awaitState call site alone broke no test at all, which
// is exactly the sibling this repository's own discipline says to check.
func TestAReadinessWaitOnADeadContainerSaysWhy(t *testing.T) {
	const denial = `level=ERROR msg="capsule boot failed" error="mkdir /run/runpool-docker: permission denied"`
	d := &fakeDaemon{
		exec: func(string, []string) (int, string, error) {
			return 0, "", errors.New("container is not running")
		},
		status: func(string) (engine.ContainerState, error) {
			return engine.ContainerState{Status: engine.StatusExited, ExitCode: SupervisorAbortedExitCode}, nil
		},
		logs: func(string, int) (string, error) { return denial + "\n", nil },
	}
	err := (&Launcher{dock: d}).awaitState(t.Context(), "capsule-1", protocol.StateWaiting)
	if err == nil {
		t.Fatal("a container that had already exited was reported as still becoming ready")
	}
	if !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("error = %q; a readiness wait that meets a dead container has to carry "+
			"what that container said, for the same reason the protocol read does", err)
	}
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("error = %q; it is one line, like its sibling", err)
	}
}

// TestACapsuleThatSaidNothingIsNotQuoted: a log that was read and was
// empty adds nothing, and an empty quotation reads as a capsule that
// said something blank rather than one that said nothing at all.
func TestACapsuleThatSaidNothingIsNotQuoted(t *testing.T) {
	d := &fakeDaemon{
		exec: func(string, []string) (int, string, error) {
			return 0, "", errors.New("container is not running")
		},
		status: func(string) (engine.ContainerState, error) {
			return engine.ContainerState{Status: engine.StatusExited, ExitCode: 127}, nil
		},
		logs: func(string, int) (string, error) { return "\n  \n\n", nil },
	}
	err := (&Launcher{dock: d}).awaitState(t.Context(), "capsule-1", protocol.StateWaiting)
	if err == nil {
		t.Fatal("a container that had already exited was reported as still becoming ready")
	}
	if strings.Contains(err.Error(), "last said") {
		t.Errorf("error = %q; blank lines are not something the capsule said", err)
	}
}

// TestAnAdoptedCapsuleIsReadInItsOwnDictionary: a controller replaced
// while capsules run adopts them, and the launch that would have checked
// their protocol belonged to the controller before it.
//
// Both bumps this protocol has had moved what an existing word means —
// version 3 split `starting` out of `waiting`, which a version 2
// supervisor still answers for the whole start preamble. A word read
// under the wrong version is refused nowhere: it is understood, wrongly,
// and `waiting` taken as proof the runner never started requeues an
// assignment whose capsule is forking a runner for it.
//
// So the version is confirmed before the word is trusted, and a capsule
// this controller cannot interview is unavailable rather than guessed
// at: an attempt held for a person is the outcome, which is what the
// lease machine does with that observation.
func TestAnAdoptedCapsuleIsReadInItsOwnDictionary(t *testing.T) {
	asked := map[string]int{}
	daemon := &fakeDaemon{
		status: func(string) (engine.ContainerState, error) {
			return engine.ContainerState{Status: engine.StatusRunning}, nil
		},
		exec: func(_ string, cmd []string) (int, string, error) {
			switch {
			case len(cmd) == 2 && cmd[0] == "cat":
				asked["protocol"]++
				return 0, "2", nil // a capsule from the release before this one
			default:
				asked["state"]++
				return 0, string(protocol.StateWaiting), nil
			}
		},
	}
	m := &Launcher{dock: daemon}

	obs, err := m.InspectExecution(t.Context(), PreparedRuntime{RuntimeID: "capsule-1"})
	if err == nil {
		t.Fatal("a capsule speaking another protocol was interviewed and believed")
	}
	if obs != assignment.ObservedUnavailable {
		t.Errorf("observation = %s; want %s — the word was read under this build's meanings",
			obs, assignment.ObservedUnavailable)
	}
	if !strings.Contains(err.Error(), "control protocol") {
		t.Errorf("the reason reads %q; an operator holding this attempt needs to know why", err)
	}
	if asked["state"] != 0 {
		t.Error("the state was asked for before the version was confirmed; " +
			"the answer would have been read under the wrong dictionary")
	}
	if asked["protocol"] != 1 {
		t.Errorf("the protocol was read %d times; want once", asked["protocol"])
	}
}

// TestInspectingAStartedCapsuleReadsNoLogs.
//
// lastWords is safe today for one reason: every path that reaches it
// runs inside prepare(), strictly before Start() authorizes the runner
// to fork, so the container whose log it reads has never executed a
// job's code. That is true of the call graph and of nothing else. There
// is no type that distinguishes a prepared runtime from a started one,
// and the architecture suite checks which packages may import which --
// it has no vocabulary for which method may be called when.
//
// So a future diagnostic added to a path that runs after Start would
// compile, pass every other test here, and quietly begin reading
// job-controlled output into an error and a log record. This is the test
// that would not pass.
//
// InspectExecution is the path that matters: it is what observes a
// capsule that has been running, including one adopted from a replaced
// controller.
func TestInspectingAStartedCapsuleReadsNoLogs(t *testing.T) {
	m := &Launcher{dock: &fakeDaemon{
		status: func(string) (engine.ContainerState, error) {
			return engine.ContainerState{Status: engine.StatusExited, ExitCode: 1}, nil
		},
		exec: func(string, []string) (int, string, error) {
			return 0, ProtocolVersion, nil
		},
		logs: func(string, int) (string, error) {
			t.Error("the capsule's log was read while observing a capsule that has run. " +
				"Everything in that log is the job's to write, and it would reach an " +
				"error string and the controller's log")
			return "", nil
		},
	}}

	_, _ = m.InspectExecution(t.Context(), PreparedRuntime{RuntimeID: "capsule-1"}) //nolint:errcheck // only that no log was read matters
}
