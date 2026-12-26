// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package app

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/assignment"
	"github.com/rhobuild/runpool/v2/internal/legacy/allocator"
	"github.com/rhobuild/runpool/v2/internal/legacy/cache"
	"github.com/rhobuild/runpool/v2/internal/legacy/capsule"
	"github.com/rhobuild/runpool/v2/internal/legacy/config"
	"github.com/rhobuild/runpool/v2/internal/legacy/lease"
	"github.com/rhobuild/runpool/v2/internal/legacy/netsandbox"
	"github.com/rhobuild/runpool/v2/internal/legacy/store"
)

// host is what a controller stands on. Serve opens it, has the doctor
// pass it and closes it.
type host struct {
	log          *slog.Logger
	store        *store.Store
	engine       containerEngine
	cgroupDriver string
	capsuleImage string
	environ      func(string) string
	// github carries the calls to GitHub; nil is the network.
	github http.RoundTripper
	// resolutions opens the maintenance socket.
	resolutions func() (net.Listener, error)
}

// containerEngine is all that a running controller asks of the daemon.
type containerEngine interface {
	capsule.Daemon
	cache.Volumes
	lease.Remover
	netsandbox.Daemon
	ownedObjects
	diskProbe
	runtimeWaiter
}

// serve runs a controller on a host that is ready, until ctx is
// cancelled, and then drains. When it returns, no goroutine that it
// started uses the host, unless it logged that a lease is still held.
func serve(ctx context.Context, cfg *config.Config, h host) error {
	log, st := h.log, h.store

	// The restricted profile's sandbox: uplink and deny-set snapshot,
	// assembled before any binding exists. A discovery failure fails
	// serve closed — a capsule must never launch with a partial policy.
	var netSandbox *netsandbox.Manager
	if cfg.Network.Profile == config.NetworkProfilePublicInternetOnly {
		var err error
		netSandbox, err = netsandbox.New(ctx, h.engine, st.InstanceID(), h.capsuleImage, cfg, log)
		if err != nil {
			return fmt.Errorf("network sandbox: %w", err)
		}
	}

	// Cache lanes are daemon-side named volumes, so there is nothing to
	// resolve about how this controller is deployed: the same volume is
	// the same object from a container or from the host, which is
	// independent of where the controller process is mounted.
	cacheMgr := cache.New(st, h.engine, st.InstanceID())

	s := &Controller{
		log:        log,
		store:      st,
		alloc:      newAllocator(cfg),
		netSandbox: netSandbox,
		ownership:  newLeaseOwnership(),
	}
	s.executor = &leaseExecutor{
		log:          log,
		store:        st,
		capsule:      capsule.NewLauncher(h.engine, h.capsuleImage),
		waiter:       h.engine,
		leases:       lease.NewManager(st, h.engine, log),
		cache:        cacheMgr,
		allocator:    s.alloc,
		ownership:    s.ownership,
		network:      netSandbox,
		cgroupDriver: h.cgroupDriver,
	}
	s.disk = newDiskMonitor(cfg, log, st, h.engine, cacheMgr, s.alloc, h.capsuleImage)
	// Before any binding serves: capacity stays closed until a current
	// measurement is durable. A failed probe does not prevent adopting
	// running capsules; the background monitor keeps retrying it.
	if err := s.disk.initialize(ctx); err != nil {
		return fmt.Errorf("initialize disk pressure: %w", err)
	}
	s.scheduler = &attemptScheduler{
		log:         log,
		store:       st,
		allocator:   s.alloc,
		ownership:   s.ownership,
		pressure:    s.currentPressure,
		createLease: s.executor.createLease,
		launch:      s.executor.runCapsule,
	}
	s.supervisor = &bindingSupervisor{
		log:                 log,
		store:               st,
		allocator:           s.alloc,
		scheduler:           s.scheduler,
		shippedCapsuleImage: h.capsuleImage,
		github:              h.github,
		byBinding:           map[assignment.BindingID]*binding{},
	}
	defer s.supervisor.closeClients()
	if err := s.supervisor.buildBindings(ctx, cfg, h.environ); err != nil {
		return err
	}
	s.reconciler = &reconciler{
		log:          log,
		store:        st,
		objects:      h.engine,
		allocator:    s.alloc,
		executor:     s.executor,
		ownership:    s.ownership,
		byBinding:    s.supervisor.byBinding,
		leaseHistory: cfg.Retention.Window(),
	}

	if err := s.reconciler.reconcile(ctx); err != nil {
		// Reconciliation starts a goroutine per adopted capsule before it
		// can fail, and nothing drains those. This ends them, and leaves
		// their leases to the next start.
		s.abandon()
		return fmt.Errorf("startup reconciliation: %w", err)
	}

	// A session owner name, not an instance id. Concatenating an
	// untyped constant onto a typed string keeps the type, so this local
	// was an assignment.InstanceID that had to be converted back at the
	// call — a name derived from an id is not that id.
	owner := "runpool-" + string(st.InstanceID())[:8]
	s.supervisor.configureSessions(owner)
	// A session the broker still holds is one the next start has to wait
	// out, and it reports that wait as a predecessor's crash. Saying so
	// here is what tells the two apart.
	defer s.supervisor.closeSessions()

	var loops sync.WaitGroup
	// Opened after the startup reconcile, so a resolution can never land
	// while the books are still being brought back to what the host
	// shows. A controller that cannot open it serves without it: the
	// offline path still exists, and stopping every tenant's CI over a
	// listener that only saves a restart is the disproportion this
	// removes.
	if ln, err := h.resolutions(); err != nil {
		log.Warn("maintenance socket unavailable; resolving a held attempt needs the controller stopped",
			"error", err)
	} else {
		loops.Add(1)
		go func() {
			defer loops.Done()
			s.serveResolutions(ctx, ln)
		}()
	}
	loops.Add(1)
	go func() {
		defer loops.Done()
		s.reconciler.run(ctx)
	}()
	loops.Add(1)
	go func() {
		defer loops.Done()
		s.disk.run(ctx)
	}()
	loops.Add(1)
	go func() {
		defer loops.Done()
		s.netSandbox.Watch(ctx, s.recordSandboxPass)
	}()
	loops.Add(1)
	go func() {
		defer loops.Done()
		s.supervisor.run(ctx)
	}()
	loops.Wait()
	return s.drain()
}

func newAllocator(cfg *config.Config) *allocator.Allocator {
	if cfg.Scheduling.Parallelism == nil {
		return allocator.New()
	}
	return allocator.NewWithGlobalParallelism(*cfg.Scheduling.Parallelism)
}

// Controller coordinates process lifecycle across the scheduler, lease
// executor, reconciler, binding supervisor, and host monitors. Domain work
// stays in those components; this type owns their startup and shutdown order.
type Controller struct {
	log   *slog.Logger
	store *store.Store
	alloc *allocator.Allocator
	// executor owns one lease from its durable claim through disposition.
	executor *leaseExecutor
	// scheduler owns admission from the durable ready queue through the
	// committed handoff to capsule execution.
	scheduler *attemptScheduler
	// reconciler owns startup recovery and periodic convergence between the
	// durable store and runtime resources.
	reconciler *reconciler
	// supervisor owns configured bindings and their provider sessions.
	supervisor *bindingSupervisor

	// ownership coordinates active lease goroutines and recovery claims. The
	// controller lifecycle only waits for it or marks unfinished work for a
	// successor; launch and reconciliation own the individual claims.
	ownership *leaseOwnership

	// disk owns the pressure level and everything that moves it. The
	// controller reads the level in force on the admission path and does
	// not otherwise take part.
	disk *diskMonitor

	// netSandbox owns the restricted profile's egress policy: the deny
	// set, the snapshot each launch is cut from, and the installs into
	// running gateways. Nil is the explicit unsafe-open-egress profile,
	// which its own methods answer for.
	netSandbox *netsandbox.Manager
}

func (s *Controller) drain() error {
	s.log.Info("draining")
	select {
	case <-s.ownership.wait():
		s.log.Info("drained cleanly")
		return nil
	case <-time.After(DrainTimeout):
		s.log.Warn("drain window elapsed; live capsules are left for the next start to adopt")
		s.abandon()
		return nil
	}
}

// abandon leaves what did not finish to the next start. It ends each wait,
// and turns the failure path behind it into a no-op, which would otherwise
// rewrite a running lease on the way down. It returns when the goroutines of
// the leases have ended, since the store closes right after.
func (s *Controller) abandon() {
	s.ownership.abandonUnfinished()
	select {
	case <-s.ownership.wait():
	case <-time.After(LeaseStopBudget):
		s.log.Error("a lease is still held after its wait was ended", "budget", LeaseStopBudget)
	}
}
