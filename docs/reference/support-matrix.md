# Support matrix

What Runpool runs on, in the words of the vocabulary from
[the product contract](../product-contract.md): **implemented** means
the code exists and the hermetic suite covers it; **tested live** means
it also passed its contract suite against a real Linux Docker host;
**release-qualified** means it passed the complete release gate on the
reference platform; **supported** means released, qualified where the
property requires it, and inside this matrix. Release qualification is
Runpool's reproducible engineering evidence, not a third-party product
certification.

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
require the host daemon to equal the release-qualification patch and it does
not reject a newer major solely for being newer.

Compatibility and support are evidence-based:

| Engine | Status |
| --- | --- |
| `< 28.0` | Incompatible: the required isolated bridge mode does not exist |
| `28.x` | Compatible floor implemented; not selected for the first release qualification |
| `29.7.2` | Latest official stable Debian 13 package at the 2026-08-16 policy review; selected for the first release qualification, and frozen as the exact reference in [`internal/legacy/platform/platform.lock.json`](../../internal/legacy/platform/platform.lock.json) |
| Other `29.x` | Expected to negotiate successfully, but must pass the complete live matrix before being listed as tested or supported |
| Future majors | Unknown until their release notes and live matrix are reviewed |

[Engine 29](https://docs.docker.com/engine/release-notes/29/) includes meaningful
changes, including a different default image store for fresh installations and
an experimental nftables backend. Engine
[API negotiation](https://docs.docker.com/reference/api/engine/) makes it a
reasonable compatibility target, not an automatic security result. The
selected 29.7.2 host must record its image store and firewall backend as part
of the no-skip qualification before the support statement expands.

## Release-qualification target

The policy selects Docker Engine
[29.7.2](https://docs.docker.com/engine/release-notes/29/#2972) from Docker's
[official stable Debian channel](https://download.docker.com/linux/debian/dists/trixie/pool/stable/amd64/).
The exact platform reference is **frozen** in
`internal/legacy/platform/platform.lock.json`, captured from the
production-class host before any candidate tag exists. Release qualification
compares an observed host against those values and fails closed on any
difference; the host under test never defines its own expectation.

| | Reference value |
| --- | --- |
| OS | Debian 13 (trixie), amd64 |
| Kernel | 6.12.101+deb13-amd64 |
| Docker Engine | **29.7.2**, stable channel |
| Engine API, containerd, runc | 1.55, aad11006b869…, v1.4.3-0-gbb14dabe |
| cgroups | v2, systemd driver |
| Storage and backing filesystem | overlayfs on ext4 |
| Rootless | no |
| Firewall backend | iptables v1.8.11 (nf_tables), nftables v1.1.3 (Commodore Bullmoose #4) |
| Buildx / Compose | v0.36.1 / 5.5.0 |
| Frozen | 2026-08-26 |
| Policy reviewed | 2026-08-16 |

Once frozen, every value is exact because a release record must identify what
actually ran. That exactness is an evidence constraint, not an operator-side
version pin. A later Docker update produces a new reviewed lock and record and
does not invalidate earlier release evidence.

## Host requirements

| Requirement | Why it is a requirement |
| --- | --- |
| Linux | The resource and network limits are cgroup v2 and kernel netfilter; nothing else provides them |
| Rootful Docker Engine | The controller holds the daemon socket and capsules are privileged |
| cgroup v2 with `memory` and `pids` | The tier envelope is enforced by those controllers; swap accounting is additionally required when a tier configures swap |
| Explicit `host.topology` | `shared-daemon` and `dedicated-daemon` have different operational contracts; inference would hide the chosen blast radius |
| Positive host reserve in shared mode | Colocated platform and application services need CPU, memory and free disk that CI cannot schedule; optional swap reserve is checked separately |
| `public-internet-only` in shared mode | Open capsule egress to host and private networks is incompatible with the coexistence contract |
| `systemd` or `cgroupfs` driver | Read from the daemon at startup; the parent form is generated for the reported driver and verified live |

**What is built and what is qualified are two lists, and neither promises
the other.**

*Built* is what [`release.yml`](../../.github/workflows/release.yml) builds:
`linux/amd64` and `linux/arm64`, which is what the pinned base images
publish. The controller is a static Go binary and the capsule's Dockerfile
builds for both.

*Qualified* is
[`internal/legacy/platform/platform.lock.json`](../../internal/legacy/platform/platform.lock.json),
one entry per platform whose suites were run and whose host facts were reviewed
and frozen. It records `amd64` today and nothing else.

So `linux/arm64` is **built and unqualified**: the build produces the
capsule image and the controller binary for it, and
[each change runs the Docker suites there](../maintainers/ci.md#the-engines-by-their-exact-version),
on a machine that GitHub hosts and that no entry names. That is a different
sentence from unsupported, and the gate says which it is: a host with no
entry fails as *not qualified on this platform*, naming the ones that are,
rather than as an architecture mismatch.

A release publishes an index per image covering both, and a standalone
binary per platform. Each platform is built on a runner of its own
architecture and the index is assembled from the digests they pushed, so
one immutable reference is correct for either: the daemon resolves the
matching child at pull time. The index assembly fails if it serves fewer
platforms than the run built.

The distribution is the same kind of statement. `debian 13 trixie` is
the reviewed selection in the entry that exists, not a constraint the
reader enforces: a host on another distribution that ran the suites can
be recorded as its own entry. What no entry can name is a platform no
release builds for.

Operating system is not on that list. A capsule runs a Linux daemon and
a Linux runner inside a container, and its limits are cgroup v2 and
kernel netfilter; there is no non-Linux variant of the base images to
build against. That is a design limit, and it is stated as a host
requirement above rather than as a policy anyone may revise.

The self-hosted release-qualification runner must use GitHub Actions Runner 2.327.1
or newer so the Node 24 runtime required by the pinned first-party actions is
available. This is CI infrastructure only; Runpool has no Node.js build or
runtime dependency.

`runpool doctor` checks the machine-verifiable requirements and refuses to
start when they are not met. In shared mode it reports a warning that a job has
the authority of root on a host with other services. Release
qualification records the host inventory and preserves unrelated container,
network and volume sentinels across controller cleanup. A host that cannot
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
| `github.com`, repository or organization scope | Qualified: this is what the release gates observe |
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
| Metrics endpoint | Not implemented, and decided against at this scope. `runpool status --json` is the machine-readable account and the runbook's "Watching an instance" says what to evaluate; the [decision record](../adrs/2026-08-28-the-status-document-is-the-metrics-interface.md) says what was rejected |
| Standby / handover for a second controller | Not implemented. A second controller gets the lock error and stops |
| Shared Docker daemon | Implemented with explicit reserves, restricted egress, ownership-verified cleanup and per-launch uplink recovery, covered by the shared controller E2E on the reference host |
| Dedicated Docker daemon | Implemented and recommended, on a machine of its own |
| Enterprise-scoped scale sets | Accepted, unqualified — see Provider support above |
| Operator-supplied capsule image | `tiers[].capsuleImage`, digest-qualified, built from the published capsule. A tier that names one is outside the configuration the gates observed, and `runpool status` reports what each tier runs |
| GitHub App credentials | Implemented. The provider client mints and refreshes the installation token; the App path has no live coverage, because proving it end to end needs an App installed on the protected fixture |
| Platform-created credential files | Implemented as a per-credential `filePermissions` ladder: `owner-only` by default, then `allow-group-read`, `allow-world-read` and `ignore-mode-and-owner`; doctor and startup warn on every policy above the default, middle-rung ownership is required only when widened bits are used, and every mode remains limited to regular files of at most 1 MiB |
| GPU and device passthrough | Not implemented. The tier envelope is cpu, memory, swap and pids; no device is part of it, and a GPU would have to be visible to the capsule and to the daemon inside it |
| Architectures other than amd64 | Not qualified. Nothing in the design restricts one — see Host requirements |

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
