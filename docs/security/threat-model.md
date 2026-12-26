# Threat model

This states what Runpool defends, what it does not, and why. An auditor
should be able to disagree with the boundary here rather than guess at
it. Where a defence is claimed, the evidence for it is named, and the name
says where that evidence comes from: a hermetic test, a suite run live
against a real Docker host, or a kernel-level measurement on the reference
platform.

## What Runpool is

A controller that watches GitHub Actions scale sets and creates one
ephemeral execution capsule per job on a single Docker host. A capsule
is **one container**: a first-party supervisor as PID 1, the runner, and
the job's own Docker daemon, all inside one aggregate cgroup, with
per-job volumes and an optional persistent cache lane. Under the
restricted network profile the capsule has no route out; its egress is a
per-capsule gateway that relays under a default-deny policy.

## Assets

| Asset | Why it matters |
|---|---|
| Provider credential — a personal access token or a GitHub App private key | Administers runners on the target; either form remains in the controller |
| Per-runner JIT bundle | Short-lived bootstrap material for one ephemeral runner; the assigned workload shares its execution identity |
| The host Docker socket | Confers host-root authority |
| The state database | Ownership records; deciding what Runpool may delete |
| Cache lanes | Build state reused across jobs of one repository |
| Job workspaces and secrets | Whatever a workflow is given at runtime |
| The host's other networks | The LAN, metadata services, and any other Docker network on the daemon |

## Trust boundary

```text
trusted:               the operator, the host, the controller, the configuration
trusted with the host: workflow code in the operator's own private repositories,
                       and everything it downloads and executes at runtime
```

**A job has the authority of root on its host.** A capsule is a privileged
container with no user namespace, and a job controls the Docker daemon inside
it. It needs no fault in the kernel, in Docker or in Runpool to act on the
host, and from there on the controller, its credential, its state and every
other service. No test holds this, because there is no boundary here to test:
it follows from the privilege that `internal/legacy/capsule` gives to every
capsule.

Two rules follow for an operator:

- run only workflows you would trust with root on that machine;
- give Runpool a machine of its own, with nothing on it that those workflows
  may not have.

Runpool V1 is a **resource-management, environment-hygiene and
network-policy boundary for CI the operator already trusts**. It is not
a sandbox for hostile code, and the documentation says so in the same
words wherever the product is deployed.

A workflow author who is trusted still runs third-party code: dependencies,
actions, containers. Per-job disposal and the egress policy limit what that
code leaves behind, and what it reaches by the network it is given. They do
not hold code that turns the capsule's privilege on the host, and nothing in
Runpool detects it.

**The target host is inside the trusted set, because the operator names
it.** A target accepts any `https` host — an Enterprise Server or a
data-residency domain speaks the same protocol — and the credential the
target references travels to that host on every call. Runpool does not
allowlist hosts; it makes the boundary visible instead: the first serve
logs, per target, the host each credential authenticates against, a host
GitHub does not operate is logged at `Warn`, and `runpool doctor` names
the host in the credential verdict and warns beside it. A mistyped host
is therefore a line in the first start's log and in every doctor run,
not a silent standing grant to whoever holds the name.

## Deployment topologies

Runpool requires an explicit host topology:

- **`shared-daemon`** is the single-server coexistence contract, for a host
  whose Engine a deployment platform is already using.
  It is supported only for private workflows the operator already authorizes
  on that host. Runpool withholds an explicit CPU, memory and free-disk reserve,
  requires restricted egress, isolates organization targets in an explicit
  runner group, and proves ownership before deleting an object. Those controls
  protect capacity and lifecycle; they do not protect colocated services from
  a job that uses its authority over the host, or from a compromised
  controller.
- **`dedicated-daemon`** gives Runpool exclusive operational ownership of the
  Engine and is the recommended posture: on a machine of its own, the only
  service of the host within a job's reach is the CI. It does not contain a
  job either.

Both topologies reject public fork workflows as a supported use. A trusted
workflow can download untrusted dependencies, so per-job disposal and egress
policy remain necessary in either topology.

## Defences and their evidence

Each defence holds against a fault, and against a job that uses the network
and the Docker daemon it is given. None holds against a job that uses its
authority over the host.

| Defence | Mechanism | Evidence |
|---|---|---|
| No state survives a job | A fresh data root of the inner daemon, workspace and control tmpfs per capsule; the data root is a volume removed with the lease | Capsule contract, live |
| A leaked runner cannot outlive its job | Ephemeral JIT runner, one job, removed on failure paths too — where the removal can be attempted and is accepted. It is not attempted for a target no longer configured or an attempt with no recorded runner id, and it is not accepted when the provider refuses to deregister one it still considers busy, or answers any other way. In every one of those the runner is left for the provider to expire; the refusal specifically is also what the controller reads as the job having been handed over | Live JIT flow, including removing a runner that never started; the refusal path is table-tested |
| Provider credentials never enter capsules; JIT state does not persist across jobs | The provider token or App private key remains in the controller. JIT arrives over exec stdin, its files are redirected to tmpfs, and it is absent from Docker configuration, environment, labels, and logs. The upstream runner requires it transiently in argv, visible to the assigned workload | Capsule contract asserts volatile materialization and no log disclosure; the controller end-to-end gate drives the same flow against a real assignment |
| A secret that the controller holds is hidden from what prints it | In the controller, the provider token, the App private key and the credential of a run have a type of their own, which a log, an error and a document print as `[hidden]`, also inside another value. A test lists the places that take the text out, each with where it goes | Table-tested: each way of printing against each kind of field, beside a plain text that has to show; a place that the list does not have fails, and so does a field with the name of a secret and another type |
| Cross-repository cache contamination | Lanes are daemon-side named volumes, exclusive per lease, named by opaque ids, reused only for the same repository and generation | Live lane contract: marker persists for the same lane, another generation is blind |
| Runpool deletes only what it owns | Instance- and lease-scoped ownership labels on every created object; creation recovery and destructive intent cleanup re-inspect ownership before acting; no daemon-wide prune | Foreign-resource contracts pass live; the controller E2E asserts unrelated container and network sentinels by exact id, and the volume by name |
| A crashed controller leaves nothing | Adoption of running capsules, sweep of orphans, singleton flock | Live SIGKILL mid-capsule, successor adopted and cleaned |
| The host cannot be starved by a job | One envelope per lease, split between the capsule and its egress gateway and placed under one parent cgroup: the capsule's aggregate covers runner, daemon and every inner container; the gateway holds the rest of the same tier, because every connection a job opens is work it performs. The doctor refuses a configuration whose full tiers plus reserve exceed the host, and the validator refuses a tier too small to split | Kernel-proven on the reference host: actual pages cross `memory.max` and produce non-zero swap; an inner OOM increments the capsule's hierarchical `oom_kill`; both containers report one parent cgroup and their limits sum to the tier; a fork storm in the gateway stops at its own ceiling |
| The host is not filled by admitting more work | Disk monitor probes the daemon's filesystem from inside it; admission closes at the soft floor, fails closed at the hard floor, and GC evicts only free lanes. A job that is already running is not stopped, and no limit bounds the disk it uses | Pressure transitions table-tested; disk-full behaviour live for both SQLite and containers |
| Egress confinement | Under `public-internet-only`, the host kernel drops anything the capsule addresses beyond its bridge; the gateway relays DNS and HTTP(S) under default-deny, resolving before dialing (rebinding defence) | Live bypass suite: no direct route anywhere, denied addresses refused by name and by address, gateway loss removes egress |
| A credential file readable by another account on the host | `owner-only` is the default and refuses every group/other bit before the token or App key is used. A deployment may name a wider `filePermissions` policy for what its platform creates; every policy above the default is warned by doctor and at startup. The two middle policies require controller ownership only when widened group/other bits are present, which preserves the compatibility and monotonicity of operator-owned `0600` files. `ignore-mode-and-owner` explicitly delegates those POSIX decisions, but no policy accepts a non-regular or larger-than-1-MiB input. The opened descriptor is inspected and then read, so a path replacement cannot substitute unverified bytes between those operations | Table-tested: every adjacent rung is monotonic over all group/other bits and both ownership states; each rung exhaustively accepts exactly the bits it names on a controller-owned file; foreign ownership is refused only when a middle rung relies on widened bits; devices and oversized files are refused under `ignore-mode-and-owner`; a refusal names the narrowest accepting rung |
| A capsule runs under the deny set in force, not the one its launch was handed | A policy change fans out to the gateways that exist; a gateway created during that window is proved by the launch that created it, before its capsule is authorized to start. A gateway that cannot be reached fails the launch, and a restriction that could neither be installed nor closed leaves the record unmoved so the next pass attempts it again | Table-tested: a gateway appearing after a pass enumerated is reloaded by its launch; an unreachable one fails it; an unchanged policy reaches no daemon; an unclosable restriction is retried |

## Known weakness

**The capsule's control surface is not a boundary against its own job.**
This is not a consequence the design accepted; the control directory's
ownership and the credential file's mode were chosen to build that
boundary, and it does not hold.

The runner holds the inner daemon's socket, which is what a CI job
needs. A container started through that socket runs as real root with no
user namespace remapping, so it can bind mount the control directory and
write the file the supervisor reports its state through — including the
one value that asks for the assignment to be served again. Hardening
inside the capsule raises the effort without closing it: the same socket
reaches PID 1's own namespaces.

What the controller does about it is partial, and worth stating as such.
The deregistration it performs when a serving ends asks the party that
assigned the work, and a refusal naming that runner as still busy
outranks the capsule's own word that it never started. So a forged
refusal-to-start cannot return an assignment to the queue while the
provider still considers it in flight. It does nothing for a forgery
made after the provider has released the runner, and it does not fire
when the deregistration cannot be attempted — a deconfigured target, no
recorded runner id, or any other failure answering. In those cases the
capsule's account is still what settles the attempt.

Every path that ends a serving asks it. They did not always: the recovery
that resumes a release an earlier process began went straight to the
finalizing transaction, so a forgery made before a crash was believed
there while the same forgery on the live path was overruled. A promise
that names no path has to hold on all of them.

The exit code is the same surface, and worth naming separately because
no adversary is required to reach it. Only one status proves the runner
never owned the job: the one the supervisor reserves for stopping before
the hand-over. Every other status is read as execution — which is the
right direction for at-most-once, and it means a supervisor the kernel
kills, an out-of-memory PID 1 on a tight tier, settles an attempt as
completed even where the runner never picked the job up. Nothing runs
twice, which is the guarantee; what is lost is the work, and it comes
back only because the provider re-offers a job whose runner never took
it. That composition is correct and it is a dependency: Runpool's
promise that accepted work is not lost rests, in this one case, on the
provider's own at-least-once delivery rather than on anything here.

Closing it properly means the controller not depending on the capsule's
account at all, which is not where the machine is today.

**Names resolve, and resolution is not confined.** The relay judges
addresses, not names, which is what makes rebinding harmless -- and it
means a name lookup itself carries whatever the job encodes in it, to
whatever server is authoritative for the zone. Permitting resolution
permits that channel. It is in scope for the workloads this design
trusts and stated here so it is a decision rather than an omission.

## Accepted exposure

These are consequences of the design, not oversights:

- **Controller compromise is host compromise.** It holds the Docker
  socket. Nothing inside the container — read-only root, dropped
  capabilities, no shell — changes that; they raise the cost of using a
  foothold, not of having one.
- **A job has the authority of root on its host**, as the trust boundary
  above says. On `shared-daemon`, the operator accepts that every job can act
  on the colocated services; use `dedicated-daemon`, on a machine of its own,
  when that is unacceptable.
- **A relaxation that did not reach a gateway is not retried.** When a
  policy change widens what a capsule may reach and one gateway does not
  take it, that capsule stays confined more tightly than the policy for
  the life of its job. The controller records the wider set and moves on:
  the cost is a job that cannot reach something it was entitled to, not a
  boundary that was crossed. A restriction that does not land is treated
  the opposite way, and closes the gateway.
- **Platform-wide volume prune bypasses Runpool's ownership model.** Docker
  treats an unattached cache lane as unused. On a shared daemon, disable
  unused-volume cleanup and any system prune that includes volumes. Image
  pruning is compatible: immutable images are pulled again when absent.
- **Fork pull requests from public repositories are out of scope**, per
  GitHub's own guidance for self-hosted runners. Configuration cannot
  express them safely, and the documentation refuses them rather than
  implying containment.
- **The assigned workload can observe its own JIT bundle.** GitHub's runner
  interface requires `--jitconfig`, and the job shares the runner's Unix
  identity. The bundle is one-run and short-lived. Runpool prevents it from
  reaching controller persistence, Docker metadata, logs, or a later workload;
  it does not claim secrecy from the workload it authorizes.
- **Only proxy-aware traffic leaves a sandboxed capsule, and CONNECT is
  a tunnel.** Direct TCP cannot leave — the host drops it — but a
  proxy-aware client can tunnel any protocol over CONNECT to an allowed
  address, on an allowed port. The port set is explicit (443 and 80);
  everything else is refused with a reason. The relay does not inspect
  what flows inside a tunnel and does not claim to. `git+ssh` and
  arbitrary TCP on other ports fail closed; a deployment that needs
  them must choose `unsafe-open-egress`, whose name is its warning
  label.

## Supply chain

- Each image is built from one base, pinned by its digest in the `FROM` line
  of its Dockerfile. The capsule's is GitHub's runner image, and the Docker
  engine inside a capsule is the one that GitHub ships in it: a fix of that
  engine arrives with a release of the runner. Neither image compiles
  anything: each copies the program that was built before it, and no other
  file of the source reaches an image build.
- A tier may run its jobs in an operator-supplied capsule
  (`tiers[].capsuleImage`, digest-qualified, built from the published
  one). That image is outside this chain by the operator's own decision,
  and `runpool status` reports which image each tier runs. **The egress
  gateway is not affected**: the container that applies the network
  policy always runs the capsule this build ships, so extending what a
  job runs in never replaces what confines it. A derived capsule that
  cannot start has its last output quoted into the controller's log, so
  an operator can read why instead of a bare exit code — bounded to a
  few lines and two kilobytes, cut from the end. That is the operator's
  own image writing into the operator's own log. The controller never reads
  the output of a capsule whose runner has been authorized to start, since a
  job can write to it, and logs no more of a runner that fails than its exit
  code: `TestAFailedRunnerIsLoggedWithoutItsOutput` and
  `TestInspectingAStartedCapsuleReadsNoLogs` hold this. What it still reads of
  such a capsule is the control surface above, and an error can quote it.
- The controller is a static binary on distroless with no shell.
- `actions/scaleset` is a Public Preview dependency: pinned, with live
  contract tests that fail when upstream behaviour drifts.
- The SQLite driver is CGo-free and covered by a durability suite — WAL
  behaviour, contention, kill-recovery rounds, disk-full on a capped
  filesystem — that runs against a Linux named volume. The
  release-qualification record for a version is produced by the protected
  release workflow, from the evidence its gates emit: the live and
  end-to-end suites on the reference host, the upstream provider contracts
  against real fixtures, and the artifact checksums.
  Each contributing suite emits a common manifest with its expected and
  executed cases, result, interval, build identity and execution environment;
  logs are retained for diagnosis but are not accepted as proof by themselves.

## What an auditor should attack first

Ranked by what would hurt most if it is wrong:

1. **Ownership scoping.** Can any input make Runpool delete a resource
   it does not own? The labels and the instance id are the only guard.
2. **Egress.** The bypass suite is the starting point, not the finish
   line: DNS tricks through the relay, proxy parsing, the gateway's own
   INPUT surface, and anything that makes a capsule's packet cross the
   host with a spoofed source.
3. **Credential containment.** Does the provider token leave the controller,
   or does JIT state reach Docker metadata, a log, the database, disk-backed
   capsule state, or a later workload?
4. **Cache lane isolation.** Can one repository's job reach another's
   lane — through the lease machine, label spoofing, or reconciliation
   after a crash? (There are no paths left to traverse; the volume
   namespace and the store are the surfaces.)
5. **Lease state machine.** Can a lease release while resources
   survive, or an admission credit leak so the host is oversubscribed?
