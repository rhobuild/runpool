// Package app owns the controller's process lifecycle: wiring
// configuration, state, GitHub and Docker into the serve loops, and
// shutting the whole thing down in order. Business rules live in the
// packages it composes.
package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/legacy/config"
	"github.com/rhobuild/runpool/v2/internal/legacy/doctor"
	"github.com/rhobuild/runpool/v2/internal/legacy/store"
)

const (
	workFolder = "_work"
	// DrainTimeout bounds the wait for capsule goroutines at shutdown. A
	// capsule running a job outlives any window worth waiting — that is
	// what adoption on the next start is for — so this is sized to be
	// spent, and to leave the deployment's stop grace period enough room
	// afterwards to close every message session. A window that outlasts
	// that grace period is never reached: the platform sends SIGKILL
	// first, the sessions stay open, and the next start waits each one
	// out as a conflict.
	//
	// Exported with SessionCloseBudget because their sum is a deployment
	// contract: the reference deployment's stop grace period is sized
	// against it, and a test of this package reads both sides.
	DrainTimeout = 60 * time.Second
	// LeaseStopBudget is how long the goroutines that the drain gave up on
	// may take to end. Each wait of theirs ends with the drain; what can
	// outlive one is a write to the store detached from it, or the removal
	// of a setup helper, and the store has to stay open for them. Each one
	// takes a moment. This is not the sum of their own limits, of fifteen
	// and thirty seconds: past it, a lease is reported as still held.
	LeaseStopBudget = 15 * time.Second
	// SessionCloseBudget bounds closing every binding's message session
	// at shutdown — all of them together, under one budget. One budget
	// and not one per binding: the deployment's stop grace period has to
	// hold drain plus this, and a bound that grew with the binding count
	// would outgrow any grace period an operator chose.
	SessionCloseBudget = 15 * time.Second
	// LoopStopBudget is how long waiting for the serve loops may take
	// once their context is cancelled. Each loop stops on that context;
	// what can outlive one is a write deliberately detached so it would
	// survive cancellation, and the longest of those is the interrupted
	// lease recovery at thirty seconds.
	//
	// Unlike the budgets above this is a claim rather than a timer.
	// Racing the wait against one would abandon a loop that is still
	// running, which falsifies what closing the sessions afterwards
	// assumes — that each binding's session field is quiescent — and
	// puts a data race on it. So the wait stays unbounded and this
	// number states what the loops must cost; the reconciler test is
	// what keeps that true.
	LoopStopBudget = 45 * time.Second
	// ShutdownBudget is the whole of it, and the number the deployment's
	// stop grace period is sized against — not a subset of its terms. A
	// grace period shorter than this ends in SIGKILL partway through,
	// which leaves every message session open for the next start to wait
	// out as a conflict.
	ShutdownBudget = LoopStopBudget + DrainTimeout + LeaseStopBudget + SessionCloseBudget
	// recoveryBudget bounds unwinding one lease after a failure.
	recoveryBudget = 2 * time.Minute
	pollBackoff    = 5 * time.Second

	// capsulePrepTimeout bounds getting a capsule to the point of running:
	// minting a credential, acquiring a lane, building the sandbox,
	// pulling and booting the image, and handing over the credential.
	// That is this instance's own work against its own daemon, so it
	// either finishes in a knowable time or something here is wrong. It
	// is deliberately generous — a cold image pull is the slow step — and
	// deliberately not the tier's ceiling, which answers a different
	// question about a different party.
	capsulePrepTimeout = 15 * time.Minute

	// interruptedLeaseBudget bounds resolving one lease left behind by a
	// previous process: reading its evidence, observing its runtime if
	// the start was authorized, and unwinding it.
	interruptedLeaseBudget = 30 * time.Second

	// inspectTimeout bounds one observation of a runtime. It reaches the
	// capsule through a `docker exec`, and an exec ends when its context
	// does and not before: a daemon that has stopped answering parks the
	// caller for as long as it is given, and neither caller can proceed
	// past it — one is a launch goroutine the drain counts, the other is
	// startup.
	//
	// It is deliberately a fraction of interruptedLeaseBudget rather than
	// equal to it. A bound equal to the budget it sits inside can never
	// take effect, and worse, an observation that spends the whole budget
	// leaves the unwinding that follows it a context with nothing left. A
	// container inspect and one supervisor exec do not need ten seconds;
	// a daemon that does is one the observation should give up on.
	inspectTimeout = 10 * time.Second

	// receiveFailuresBeforeReopen is how many consecutive polls may fail
	// before the binding stops trusting its session. The upstream client
	// refreshes an expired session itself and leaves the handle dead when
	// that refresh fails, so a run of identical failures is the shape a
	// dead session takes. Three keeps a transient 5xx from costing a
	// session while still recovering within a minute.
	receiveFailuresBeforeReopen = 3

	// A session left by a crashed controller lingers in the broker until
	// it expires by inactivity; the successor already holds the local
	// lock, so the loop waits it out rather than giving up on the binding.
	sessionConflictBackoff = 10 * time.Second
	// sessionConflictGrace is how long a broker may hold a predecessor's
	// session before the wait stops being ordinary. The broker expires a
	// session by inactivity well inside this, so past it the binding is
	// taking no new work for a reason that will not resolve itself. It
	// keeps serving what it already holds, and the reason it records
	// changes to say both of those things -- the report holds one string
	// per binding, and waiting one out and being stuck behind one have to
	// read differently in it.
	sessionConflictGrace = 5 * time.Minute
)

type Options struct {
	CapsuleImage string
	StateDir     string
	Environ      func(string) string
}

// Serve runs the controller until ctx is cancelled, then drains.
func Serve(ctx context.Context, cfg *config.Config, opts Options) error {
	log := newLogger(cfg.Observability.Log)
	log.Info("host topology selected", "topology", cfg.Host.Topology,
		"reserve_cpu", cfg.Host.Reserve.CPU.String(),
		"reserve_memory", cfg.Host.Reserve.Memory.String(),
		"reserve_swap", cfg.Host.Reserve.Swap.String(),
		"reserve_free_disk", cfg.Host.Reserve.FreeDisk.String())

	// The network profile decides the capsule topology. The restricted
	// profile builds its sandbox in serve, once the daemon is connected;
	// unsafe-open must keep being an explicit, logged choice.
	if cfg.Network.Profile == config.NetworkProfileUnsafeOpen {
		log.Warn("network profile is unsafe-open-egress: capsules reach whatever this host reaches, including the LAN and host services")
	}

	capsuleImg, err := CapsuleImage(opts.Environ, opts.CapsuleImage)
	if err != nil {
		return err
	}
	log.Info("capsule image", "image", capsuleImg)

	lock, err := store.TryAcquire(opts.StateDir)
	if err != nil {
		if errors.Is(err, store.ErrLockHeld) {
			return fmt.Errorf("%w; only one controller may use a state directory", err)
		}
		return err
	}
	defer lock.Release()

	st, err := store.Open(opts.StateDir, cfg.Scheduling.RetryBudget)
	if err != nil {
		return err
	}
	defer st.Close()
	log = log.With("instance", st.InstanceID()[:8])

	dock, err := docker.New(ctx)
	if err != nil {
		return err
	}
	defer dock.Close()
	dock.OnCleanupError(func(name string, err error) {
		// The ownership labels guarantee a later sweep finds it, but a
		// helper that outlives its task is worth seeing now.
		log.Warn("a setup helper could not be removed", "container", name, "error", err)
	})

	// The daemon's own facts, read once. The cgroup driver decides the
	// form of every lease's parent cgroup, and the daemon rejects the
	// wrong form — so it is read from the host rather than assumed.
	hostInfo, err := dock.Info(ctx)
	if err != nil {
		return fmt.Errorf("read daemon facts: %w", err)
	}

	// The host contract is checked before anything is created on GitHub:
	// a host that cannot honour it must fail here, not midway through a
	// job. Live credential checks are left to `runpool doctor`, so a
	// transient API failure never blocks a restart with running capsules.
	report := doctor.Run(ctx, doctor.Options{
		Config:   cfg,
		Docker:   dock,
		StateDir: opts.StateDir,
		Environ:  opts.Environ,
	})
	for _, res := range report.Results {
		switch res.Status {
		case doctor.Fail:
			log.Error("doctor", "check", res.Name, "detail", res.Detail, "fix", res.Fix)
		case doctor.Warn:
			log.Warn("doctor", "check", res.Name, "detail", res.Detail, "fix", res.Fix)
		default:
			log.Debug("doctor", "check", res.Name, "detail", res.Detail)
		}
	}
	if !report.OK() {
		return errors.New("host does not meet the runtime contract; run `runpool doctor` for the full report")
	}

	return serve(ctx, cfg, host{
		log:          log,
		store:        st,
		engine:       dock,
		cgroupDriver: hostInfo.CgroupDriver,
		capsuleImage: capsuleImg,
		environ:      opts.Environ,
		resolutions:  func() (net.Listener, error) { return listenForResolutions(opts.StateDir) },
	})
}
