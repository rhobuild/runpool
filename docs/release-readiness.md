# Release readiness

A version is **release-qualified** only when every gate below has passed for
its exact commit, image digests and host platform. This document contains the
objective publication gates; it is not a development log.

## Release target

Docker Engine 29.7.2, the latest official stable Debian 13 package at the
2026-08-16 policy review, is what every release so far has been qualified
against. The exact platform reference in
[`internal/legacy/platform/platform.lock.json`](../internal/legacy/platform/platform.lock.json)
is `frozen`: the production-class host's kernel, API, runtime, cgroup, storage,
firewall, Buildx and Compose facts were captured on 2026-08-26 and reviewed
before any candidate tag existed, which is the point of freezing them there.

A release does not re-freeze it. The lock is reviewed evidence about a
host, so it stands until the host changes, and one lock has carried every
release since `v1.0.0`. Changing Docker — or standing up a host whose
eighteen facts differ in any one place — requires a new reviewed lock and
a complete no-skip qualification run against it.

That exact host is an evidence reference, not an operator-side version pin.
Runtime admission requires Docker Engine 28.0 or newer and the capabilities it
uses. A newer daemon is not rejected for being newer, but it does not become a
tested or supported platform until it passes the relevant live matrix.

## Required gates

Whether a given version cleared them is not recorded here. It is in the
`release-qualification.json` that ships with that version's release, bound to
the commit and the image digests it was produced from.

| Gate | Completion evidence |
| --- | --- |
| Hermetic CI | `ci.yml` passes the rules of the Go code, race, sqlc parity, builds, vulnerability scan, and image build; its aggregate manifest names every successful boundary |
| Candidates on each engine | Each machine that [the page of the checks](maintainers/ci.md#the-images-of-a-release) names pulls both candidates by digest with no login, finds that they are of this commit and this version, and passes every Docker suite with that capsule; `release.json` names the engines, and the release has it |
| Live Docker contracts | Docker, capsule, egress, cache, SQLite, and lifecycle suites pass without skips on the reference host |
| Upstream provider contracts | Live GitHub Actions contracts pass without skips using short-lived GitHub App installation tokens |
| Controller end-to-end workload | The exact controller runs in `shared-daemon`, receives real fixture assignments, launches the exact capsule candidate under restricted egress, completes checkout, dependency download, Docker build and registry push, proves cache reuse and generation isolation, survives `SIGKILL` through successor adoption, removes owned resources, and preserves unrelated container and network sentinels by exact id and the volume sentinel by name. The workload passes once on `ubuntu-24.04` for portable coverage and once on the exact reference host for release authorization |
| Host topology contracts | Shared mode enforces positive reserves, restricted egress, organization runner-group isolation, ownership-verified cleanup and idle-uplink recovery; the shared controller E2E and common Docker contracts pass on the reference host |
| Scheduling and swap envelope | Global and tier parallelism constrain provider announcements and local admission through restart and quarantine; preflight proves the worst admitted CPU, memory, and swap set plus host reserve fits; a real capsule drives pages beyond `memory.max`, observes non-zero `memory.swap.current`, and attributes an inner workload's OOM through the aggregate cgroup |
| Immutable release candidates | Controller and capsule images are built before qualification and identified by digest; the standalone binary and completions are retained by checksum; publication promotes or downloads those exact bytes without rebuilding |
| Exact platform match | The reviewed lock is frozen before the candidate; every observed fact matches and missing facts fail the gate |
| External security review | Findings affecting the release boundary are [resolved or explicitly accepted](security/review-findings.md) before release approval |
| Release authorization | The protected `release` environment approves publication only after all prior gates pass |

The release-qualification host also needs GitHub Actions Runner 2.327.1 or
newer and access to protected upstream and end-to-end fixtures. These are
infrastructure prerequisites, not substitutes for a passing gate.

## Release mechanics

A protected SemVer tag starts the release workflow. The workflow:

1. compiles the programs of that commit once for each platform, and pushes
   immutable controller and capsule candidates that hold them; the standalone
   binary is the controller image's own file;
2. runs the gate of every change with those two images, on each engine that a
   check names, and states in `release.json` which engines judged them;
3. qualifies that exact commit, both image digests and the retained artifact
   checksums, running the live and end-to-end suites on the reference host;
4. requires hermetic CI, live Docker and provider contracts, and the real
   controller end-to-end workload with no skipped required contract;
5. creates `release-qualification.json` only after every structured suite
   manifest proves the complete expected case set, then verifies the record
   again against the commit and candidate digests at publication;
6. promotes the qualified image digests and publishes the already-built
   standalone artifacts without rebuilding them;
7. creates provenance and SBOM attestations; and
8. creates a draft GitHub release behind the protected `release` environment.

The workflow cannot publish from a branch, a different commit, an unmeasured
platform, a different image, or a post-qualification rebuild.

## Release decision

Do not publish while any required gate above is outstanding. Green hermetic CI
is necessary but does not substitute for the controller end-to-end evidence,
the external security review, or the no-skip live release-qualification run.
