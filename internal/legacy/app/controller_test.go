// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/assignment"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/legacy/config"
	"github.com/rhobuild/runpool/v2/internal/legacy/store"
)

// unanswered is a GitHub that never answers. It counts how many times the
// idle connections to it were closed.
type unanswered struct{ closed int }

func (*unanswered) RoundTrip(req *http.Request) (*http.Response, error) {
	<-req.Context().Done()
	return nil, req.Context().Err()
}

func (u *unanswered) CloseIdleConnections() { u.closed++ }

// oneJob is a daemon on which one capsule runs, and its job never ends.
// What it does not answer panics, so a test that asks more says so.
type oneJob struct {
	containerEngine
	*fakeProbe
	lease assignment.LeaseID
	// networks fails the sweep, which comes after the capsule is adopted.
	networks error
	ended    int
}

func (o *oneJob) ListOwnedContainers(context.Context, assignment.InstanceID) ([]engine.OwnedContainer, error) {
	return []engine.OwnedContainer{{ID: "runner", Role: engine.RoleCapsule, LeaseID: o.lease, Running: true}}, nil
}

func (o *oneJob) ListOwnedNetworks(context.Context, assignment.InstanceID) ([]engine.OwnedResource, error) {
	return nil, o.networks
}

func (o *oneJob) ListOwnedVolumes(context.Context, assignment.InstanceID) ([]engine.OwnedResource, error) {
	return nil, nil
}

func (o *oneJob) OwnedVolumeUsage(context.Context, assignment.InstanceID) ([]engine.VolumeUsage, error) {
	return nil, nil
}

func (o *oneJob) ProbeFilesystemFree(ctx context.Context, image string, id assignment.InstanceID) (engine.FilesystemFree, error) {
	return o.fakeProbe.ProbeFilesystemFree(ctx, image, id)
}

func (o *oneJob) WaitExit(ctx context.Context, id string) (int64, error) {
	defer func() { o.ended++ }()
	return silent{}.WaitExit(ctx, id)
}

// TestServeEndsWhatItStarts: Serve closes the store and the engine when
// serve returns, so nothing of it may still be using them, and the job that
// runs is left for the next start. A goroutine that is left also fails the
// test, because a simulated clock cannot end with one.
func TestServeEndsWhatItStarts(t *testing.T) {
	const stop = 10*time.Minute + 30*time.Second
	for name, tc := range map[string]struct {
		networks error
		took     time.Duration
	}{
		"stopped while a job runs":          {took: stop + DrainTimeout + moment},
		"a start that fails, a job adopted": {networks: errDaemon, took: moment},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tiers := []config.TierBinding{{TierID: "standard", ScaleSetName: "runpool-standard"}}
				cfg := &config.Config{
					Credentials: []config.Credential{{ID: "gh", TokenEnv: "TOKEN"}},
					Targets: []config.Target{
						{ID: "app", URL: "https://github.com/acme/app", CredentialID: "gh", Tiers: tiers},
						{ID: "web", URL: "https://github.com/acme/web", CredentialID: "gh", Tiers: tiers},
					},
					Tiers: []config.Tier{{ID: "standard", Parallelism: 1}},
				}
				config.ApplyDefaults(cfg)
				cfg.Network.Profile = config.NetworkProfileUnsafeOpen

				h := newHarness(t, 1)
				h.inStore(func(tx *store.Tx) (err error) {
					h.bind.bindingID, err = tx.EnsureBinding("app", assignment.ProviderGitHubActions,
						configuredBindingKey(cfg.Targets[0], "runpool-standard"))
					return err
				})
				if err := h.deliver(demand("job-live", "app", 42)); err != nil {
					t.Fatal(err)
				}
				lease, _ := leaseFor(t, h, "job-live")

				var written strings.Builder
				github := &unanswered{}
				daemon := &oneJob{fakeProbe: h.probe, lease: lease.ID, networks: tc.networks}
				ctx, cancel := context.WithTimeout(t.Context(), stop)
				defer cancel()
				start := time.Now()
				err := serve(ctx, cfg, host{
					log:          slog.New(slog.NewTextHandler(&written, nil)),
					store:        h.store,
					engine:       daemon,
					capsuleImage: "capsule",
					environ:      func(string) string { return "t0ken" },
					github:       github,
					resolutions:  func() (net.Listener, error) { return nil, errors.New("no socket in a test") },
				})
				if !errors.Is(err, tc.networks) {
					t.Fatalf("serve ended with %v; want %v", err, tc.networks)
				}
				if took := time.Since(start); took != tc.took {
					t.Errorf("serve returned after %v; want %v", took, tc.took)
				}
				if daemon.ended != 1 {
					t.Error("serve returned while the job was still awaited")
				}
				if github.closed != len(cfg.Targets) {
					t.Errorf("%d clients were closed; want one for each of the %d targets", github.closed, len(cfg.Targets))
				}
				if got := reloadLease(t, h, lease.ID).State; got != store.LeaseReserved {
					t.Errorf("the lease is %s; want it left %s", got, store.LeaseReserved)
				}
				if tc.networks == nil && !strings.Contains(written.String(), "adopting running capsule") {
					t.Errorf("the job was never adopted:\n%s", &written)
				}
			})
		})
	}
}
