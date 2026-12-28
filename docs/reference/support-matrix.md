# Support matrix

What Runpool runs on. *Implemented*, *tested live*, *release-qualified* and
*supported* have the meaning that
[the product contract](../product-contract.md#the-vocabulary) gives them.

This page draws the line between what a release proved and what it assumed. A
property appears as tested or supported only once the live matrix behind it has
run against a real host; the evidence each gate leaves is in
[release readiness](../release-readiness.md).

## Runtime compatibility

Runpool requires Docker Engine 28.0 or newer because its restricted network
profile depends on the `isolated` gateway mode introduced in
[Engine 28](https://docs.docker.com/engine/release-notes/28/). The version is
the floor, not the proof: the preflight builds one such bridge and checks the
daemon assigned it no host address, because a daemon that does not recognise
the option accepts the request and drops it in silence. The
controller negotiates a mutually supported Engine API version; it does not
require the host daemon to equal one that proved the release, and it does not
reject a newer major solely for being newer.

Compatibility and support are evidence-based:

| Engine | Status |
| --- | --- |
| `< 28.0` | Incompatible: the required isolated bridge mode does not exist |
| `28.x` | Compatible floor implemented; no release is proved on it |
| The engines of [the machines below](#where-a-release-is-proved) | A release is proved on them |
| Other `29.x` | Expected to negotiate successfully, but must pass the complete live matrix before being listed as tested or supported |
| Future majors | Unknown until their release notes and live matrix are reviewed |

[Engine 29](https://docs.docker.com/engine/release-notes/29/) includes meaningful
changes, including a different default image store for fresh installations and
an experimental nftables backend. Engine
[API negotiation](https://docs.docker.com/reference/api/engine/) makes it a
reasonable compatibility target, not an automatic security result. So the
machines that prove a release have each of the two image stores, and the name of
a machine says which one it has.

## Where a release is proved

This section is about the releases of this tree. What proved a published version is
in this page at its tag, and in the record that the release has:
`release-qualification.json` up to v1.3.0, and `release.json` after it.

A release is proved on machines that GitHub hosts. Six of them have an engine that
the repository installs by its exact version, from
[Docker's own packages](https://download.docker.com/linux/ubuntu/):

| Docker Engine | Image store | System | Architectures |
| --- | --- | --- | --- |
| 29.10.2 | containerd | Ubuntu 26.04 | amd64, arm64 |
| 29.10.2 | overlay2 | Ubuntu 24.04 | amd64, arm64 |
| 29.10.1 | overlay2 | Ubuntu 24.04 | amd64, arm64 |

Each one pulls both images of the release by digest, passes every Docker suite with
that capsule, and leaves what its engine said of itself in the `release.json` that
the release has. [The page of the checks](../maintainers/ci.md#the-images-of-a-release)
says how.

Three suites run on amd64 with Ubuntu 24.04 alone, with the Docker Engine that GitHub
has on that machine, whose version is not chosen here: the end-to-end workload of the
controller, the durability suite and the lifecycle drills. The first drives the two
images of the release, and `release.json` names its engine too. The other two judge the
code of its commit.

No machine of a release has another distribution, its kernel or its own package of
Docker, the driver `cgroupfs`, or the nftables backend, so what is said here of one of
those is expected and not proved. The table is where the evidence comes from, and not a
version pin for whoever runs Runpool.

## Host requirements

| Requirement | Why it is a requirement |
| --- | --- |
| Linux | The resource and network limits are cgroup v2 and kernel netfilter; nothing else provides them |
| Rootful Docker Engine | The controller holds the daemon socket and capsules are privileged |
| cgroup v2 with `memory` and `pids` | The tier envelope is enforced by those controllers; swap accounting is additionally required when a tier configures swap |
| Explicit `host.topology` | `shared-daemon` and `dedicated-daemon` have different operational contracts; inference would hide the chosen blast radius |
| Positive host reserve in shared mode | Colocated platform and application services need CPU, memory and free disk that CI cannot schedule; optional swap reserve is checked separately |
| `public-internet-only` in shared mode | Open capsule egress to host and private networks is incompatible with the coexistence contract |
| `systemd` or `cgroupfs` driver | Read from the daemon at startup; the parent form is generated for the reported driver. It is verified live for `systemd`, and by the hermetic suite for `cgroupfs` |

**What is built is what is proved.** [`release.yml`](../../.github/workflows/release.yml)
builds `linux/amd64` and `linux/arm64`, which is what GitHub's runner image publishes,
and the machines above judge both.

A release publishes an index per image covering both, and a standalone
binary per platform. Each platform is built on a runner of its own
architecture and the index is assembled from the digests they pushed, so
one immutable reference is correct for either: the daemon resolves the
matching child at pull time. The index assembly fails if it serves fewer
platforms than the run built, and the release if an image or a program is for an
architecture that no machine above has.

No other operating system is built for. A capsule runs a Linux daemon and
a Linux runner inside a container, and its limits are cgroup v2 and
kernel netfilter; there is no non-Linux variant of the base images to
build against. That is a design limit, and it is stated as a host
requirement above rather than as a policy anyone may revise.

`runpool doctor` checks the machine-verifiable requirements and refuses to
start when they are not met. In shared mode it reports a warning that a job has
the authority of root on a host with other services. The end-to-end workload
of a release verifies that the cleanup of the controller preserves unrelated
container, network and volume sentinels. A host that cannot
honour the machine contract must fail at startup, not midway through a job.

## Provider support

| Provider | State |
| --- | --- |
| GitHub Actions | The single adapter: implemented, tested live |
| Anything else | Not implemented and not promised |

Within GitHub, three things are configurable and only some of them have
been run. The distinction is deliberate: a target is refused for not
working, never for being unfamiliar, so what is *qualified* is stated
separately from what is *accepted*.

| Target | State |
| --- | --- |
| `github.com`, repository scope | Qualified: the end-to-end workload of each release runs there |
| `github.com`, organization scope | Tested live: the provider contracts run there each week, and no gate of a release does |
| Enterprise Cloud with data residency (`*.ghe.com`) | Accepted, unqualified. It is GitHub's own hosted service under another hostname and reaches the same endpoints |
| GitHub Enterprise Server | Accepted, unqualified. The provider client derives its API under `/api/v3`, using the same endpoints |
| Enterprise scope (`/enterprises/<name>`) | Accepted, unqualified, and the least exercised of the three: runner registration goes to an endpoint no suite in this repository reaches |

Unqualified means no gate has observed it, which is neither a promise nor
a denial. `runpool doctor` makes a real call against whatever host and
scope a deployment configures, so an operator learns in one command
rather than at the first job.

The lifecycle and state core is provider-neutral by construction — no core
package imports the adapter — but public configuration currently describes
GitHub Actions. A neutral domain is
not a second adapter, and this matrix does not pretend otherwise.

## Scope and feature support

| Feature | State |
| --- | --- |
| Repository-scoped scale sets | Implemented, tested live |
| Organization-scoped scale sets | Implemented, tested live |
| Persistent cache lanes | Implemented; manager and named-volume reuse pass live contracts. **Repository-scoped only** and off by default, because a lane is durable state an operator opts into |
| Restricted egress (`public-internet-only`) | Implemented and tested live; direct egress denied, proxy HTTP and CONNECT limited to allowed addresses on ports 80/443 |
| Open egress (`unsafe-open-egress`) | Implemented; the name is the warning, and it is logged loudly at startup |
| IPv6 for capsules | Not implemented. The sandbox denies it and the validator refuses a configuration claiming otherwise |
| Metrics endpoint | Not implemented, and decided against at this scope. `runpool status --json` is the machine-readable account and the runbook's "Watching an instance" says what to evaluate; the [decision record](../adr/2026-08-28-the-status-document-is-the-metrics-interface.md) says what was rejected |
| Standby / handover for a second controller | Not implemented. A second controller gets the lock error and stops |
| Shared Docker daemon | Implemented with explicit reserves, restricted egress, ownership-verified cleanup and per-launch uplink recovery, covered by the end-to-end workload of the controller |
| Dedicated Docker daemon | Implemented and recommended, on a machine of its own |
| Enterprise-scoped scale sets | Accepted, unqualified — see Provider support above |
| Operator-supplied capsule image | `tiers[].capsuleImage`, digest-qualified, built from the published capsule. A tier that names one is outside the configuration the gates observed, and `runpool status` reports what each tier runs |
| GitHub App credentials | Implemented. The provider client mints and refreshes the installation token. A person tries it with the key of an App against the real GitHub, by the workflow `GitHub jobs`; the end-to-end workload of a release uses a token, so no gate of a release drives this path |
| Platform-created credential files | Implemented as a per-credential `filePermissions` ladder: `owner-only` by default, then `allow-group-read`, `allow-world-read` and `ignore-mode-and-owner`; doctor and startup warn on every policy above the default, middle-rung ownership is required only when widened bits are used, and every mode remains limited to regular files of at most 1 MiB |
| GPU and device passthrough | Not implemented. The tier envelope is cpu, memory, swap and pids; no device is part of it, and a GPU would have to be visible to the capsule and to the daemon inside it |
| Architectures other than amd64 and arm64 | Not built. GitHub's runner image, which the capsule is built from, publishes no other one |

## What is explicitly out of scope

- **Public fork pull requests.** Per GitHub's own guidance for
  self-hosted runners. Runpool is a resource, hygiene and network-policy
  boundary for CI you already trust — not a sandbox for hostile code.
- **Treating shared mode as hostile-code containment.** A job has the authority
  of root on the host, and so can affect colocated services.
- **Platform-wide volume prune in shared mode.** It bypasses Runpool's cache
  ownership and retention policy.
- **Transparent L3 egress** under the restricted profile: direct TCP,
  `git+ssh`, other ports, non-DNS UDP, and proxy-unaware clients fail closed.
- **A compatibility window for pre-release schemas.** A database written
  by an unknown build is refused with instructions, not repaired.

## Where the escalation goes

See [SUPPORT.md](../../SUPPORT.md) for where to ask, and
[SECURITY.md](../../SECURITY.md) for how to report a vulnerability —
never a public issue.
