# Architecture

This page says what the programs of Runpool are made of. The decisions behind it, with
their reasons, are in the [records](adr/README.md).

## The shape

```text
cmd/runpool                            the controller and the commands of an operator
    -> internal/command                one tree of commands, with their options and exit codes
        -> internal/config             the configuration, which is read whole or refused
        -> internal/migration          what an older version left, and the way from it
        -> internal/controller         joins the parts of the program that serves
            -> internal/runners        how many runners there are, and the life of each one
            -> internal/scalesets      the scale sets that GitHub has to hold
            -> internal/runnerimage    the image in which the next runner of a profile begins
            -> internal/capsule        the network, the gateway and the container of one job
            -> internal/isolation      the check that the machine keeps a job in
            -> internal/disk           how much is free where jobs write
            -> internal/hostnet        the networks, addresses and links of a machine
            -> internal/state          what stays from one start to the next, in SQLite
            -> internal/githubactions  the calls to GitHub
            -> internal/engine         the port of the container engine
                -> internal/engine/docker
                                       its one adapter
        -> internal/doctor             what would keep a controller from serving
        -> internal/status             the document of an instance, and its page
        -> internal/uninstall          takes away what an instance made
    -> internal/version                the version and the commit of the program

cmd/runpool-helper                     pid 1 in the container of a job and in its gateway,
                                       for Linux alone
    -> internal/helper                 the life of a capsule, from its order to its end
        -> internal/helper/protocol    what the controller and the helper say to each other
    -> internal/gateway                the one neighbour of a capsule: its rules and its names
        -> internal/egress             what a job may reach
    -> internal/isolation/probe        tries from inside what a job must not reach
        -> internal/isolation/witness  which numbers reached a machine, and who sends them
        -> internal/hostnet
    -> internal/netroute               by which way a container sends, and whom it asks for names
```

The small packages that several of these share are not in the tree. The comment of each
package says what it is for.

`internal/controller` is the one place that joins what decides to what acts.
`internal/runners` and `internal/scalesets` decide over the runners and the scale sets, and
know neither SQLite, nor Docker, nor the client of GitHub: the arrow never points from them
to one of those. Of the product, `internal/githubactions` alone imports the client of
GitHub, and `internal/engine/docker` alone that of Docker.

`internal/engine` has two vocabularies. The interface `Engine`, with the types in the files
beside it, is everything that version 2 may ask of an engine, by its property and never by
the name of a driver. The one of `engine.go` is of version 1, but for the errors, the kinds of an
object and the short form of an id, which both use.

Tests alone import four packages: `internal/githubactions/simulator`, which answers over
HTTP as GitHub does, `internal/engine/enginetest`, which is an engine in memory,
`internal/gateway/gatewaytest`, which has the gateways of that engine, and
`internal/state/statetest`, whose store is a real one that fails when a test asks for it.
They stay out of the product: a server that accepts a known token, or a store that loses
what it was told, has no place in a release.

The programs of the repository itself are in `tools/`, each in a folder: those
that check and build it, the one that writes `docs/cli.md`, and the pins of the
programs of other authors. Of the product they use `internal/atomicfile` and
the words of `internal/helper/protocol` alone, but for `tools/reference`, which
asks `internal/command` for the texts of that page. `Dockerfile`, at the root, is
the recipe of the image. `tools/check` and `tools/retry` are tools of
`go.mod`, since `go tool` keeps the code that a program ends with and the signals
that it gets. `tools/cell/install` is compiled before it runs, as root, and the
others run through `go run`.

## The code of version 1

`internal/legacy` has the product of version 1 with its tests. No program of this tree
starts it, and version 2 imports nothing of it but in tests that ask version 1 itself.
`internal/assignment` stands outside it because the adapters still take its types.

The sections below, up to *Further reading*, describe that code. What version 2 does
instead is in the [records](adr/README.md), and what it keeps a job from is in the
[threat model](threat-model.md).

## One job, one capsule, one budget

A capsule is a single container: a first-party supervisor as PID 1, the
GitHub Actions runner, and the job's own Docker daemon, with every
container the job launches inside it. One container means one aggregate
cgroup, so what a job starts through its Docker daemon stays in its tier.
The capsule is privileged, which gives a job the authority of root on the
host: the [threat model](threat-model.md) says what follows.

The long-lived provider credential remains in the controller and never enters a
capsule. A per-runner JIT bundle travels over `exec` stdin onto a 0600 tmpfs;
the supervisor redirects the configuration files named by that bundle onto the
same tmpfs. GitHub's runner interface requires the encoded bundle as
`--jitconfig`, so it is transiently visible in the runner process's argv and to
code with the same process-inspection authority. That exposure is explicit:
Runpool relies on the bundle being one-run and short-lived, and does not claim
to isolate it from the workload it authorizes. It never enters controller
state, Docker container configuration, labels, environment variables, or logs.

Under the restricted network profile the capsule has **no route out**:
its bridge is internal in Engine 28's isolated gateway mode, so the
host kernel drops anything it addresses beyond that bridge. That deny
lives in the host's namespace, so no route or rule that a job changes in
its own lifts it. Egress is a per-capsule gateway that resolves names and
opens connections on the capsule's behalf, checking every resolved address
against the policy — which is also why DNS rebinding changes nothing: the
address checked is the address dialed.

The gateway is inside the lease's budget, not beside it. The tier is
split — a fixed reserve for the gateway, the rest for the capsule —
and both run under one parent cgroup, so the sum is the tier by
construction.

## Identity, and why work is never lost

Two keys carry the whole delivery machine:

- a **delivery** is `(binding, source delivery key)` — the provider's
  own message identity;
- an **attempt** is `(delivery, source workload key)` — one execution
  of one workload.

Provider identifiers that are *observed metadata* rather than identity
— runner request ids, workflow run ids — live in 1:1 adapter tables and
are never keys. A partial unique index allows one open attempt per
workload, which is what makes a redelivery idempotent. A requeued
assignment carries the same workload key, so the index does not tell the
two apart: it is what forces the requeue to supersede the open attempt
instead of opening a second one beside it.

The delivery also carries a digest of its assigned payload and the semantic
name of the encoding that produced it. The current encoding is canonical and
length-prefixed; a historical row is compared with the encoder named beside
its digest. An exact historical redelivery therefore remains idempotent, while
structurally different content under the same provider key still fails closed
as contract drift.

Nothing is acknowledged before it is durable. Execution evidence is
monotonic and never guesses: `not_started`, `runtime_prepared`,
`execution_start_authorized`, `running_observed`, `exit_observed`.
Where evidence cannot decide, the attempt goes to manual review with a
reason, rather than being settled by inference.

**The attempt owns that evidence, and its disposition.** A
`capsule_lease` is the lifecycle of the host resources an attempt
consumes — reserved, provisioning, runtime registered, workload
running, draining, cleaning, released — and nothing more. It carries a
binding, the attempt it serves and the runtime's registered name; it
carries no provider identifier at all. Keeping the two apart is what
stops a cleanup state being read as an execution outcome, which is how
a job that never ran gets settled as if it had.

It does carry one measurement: what its own serving established about
whether the workload began. That is not lease state and is never read as
any — the disposition still rules on the attempt, from evidence and
from a proof. It is kept because cleanup can fail and be retried, and
the pass that measured the proof is then not the pass that disposes of
the attempt; a retry arrives having measured nothing, and would settle a
job that never ran.

An attempt whose work provably never began returns to the servable queue
and is served again, so it holds one lease per serving: at most one live
at a time, and the released ones are the record of what it cost. The
retry budget is what ends that — a failure that repeats is not one more
retries fix, so the attempt goes to review rather than being served
without limit.

The schema is one reviewed baseline, not a development history:
`000001_initial` is the whole of it, and a migration added to it is
forward-only and immutable. There are no
down scripts — restoring the backup taken before a migration is the
rollback, because a down script claims every schema change is
losslessly reversible and a dropped column is not.

## Everything created is recorded before it exists

Every external object is created under a durable **resource intent**:
planned, then creating, then confirmed with its id. A crash anywhere
leaves an intent whose deterministic name either finds the object or
proves its absence. Ownership is proven by labels, never by name — a
name collision is refused rather than adopted. One create needs the adapter
to make that true: the daemon answers a taken volume name with the volume
that is already there and no error, so the adapter inspects first and
reports the collision the rest of the port is built on. Destructive recovery repeats
that proof immediately before removal, using the expected instance and lease;
a stale intent cannot delete a foreign object that later reused its name.

A lease's admission credit is released only after the transaction that verifies
zero remaining intents commits.

## Capacity is credit

A tier holds as many credits as its configured parallelism. Running capsules hold theirs;
free credits follow demand, max-min fair; one still-unclaimed credit is
the tier's rotating discovery credit, which is what keeps a binding
with no demand signal from going blind to its own queue. The sum a tier
desires never exceeds it. All binding loops read the same immutable,
generation-tagged allocation plan; batch water-filling bounds a rebuild by the
number of bindings and the logarithm of configured parallelism. Capacity that
may still be in force at the provider
is accounted separately: increases reserve before polling, decreases release
only after a successful poll. The current holder's empty poll rotates
discovery, and a holder that gains demand or work passes the credit on at
that moment rather than keeping it parked — including through a hold's
thaw, since bindings keep gaining work while held.

When `scheduling.parallelism` is configured, the same accounting also has an
instance-wide ceiling across every tier and target. Provider announcements and
local admission consume the same credits, and startup adoption restores the
count before new work can enter. With no global limit, tiers remain independent.

Ready work remains in SQLite until a credit can serve it. The scheduler reads
that FIFO in batches bounded by both currently reservable capacity and a fixed
64-row ceiling, then claims each attempt and creates its lease in one
compare-and-swap transaction. Backlog depth therefore does not determine the
controller's query result size, and concurrent scheduling passes cannot create
two leases for one attempt.

## The host is a budget too

A monitor measures the daemon's filesystem from inside it and the
daemon-accounted size of every cache lane, and a pure state machine
decides the level: unknown, normal, high, soft emergency, hard emergency.
Recovery is hysteretic. High collects garbage; soft closes admission
and collects aggressively; hard fails closed and deletes nothing. Unknown
also closes admission: construction holds the allocator, startup performs a
fresh measurement before provider sessions are built, and a failed probe
persists unavailable facts rather than inheriting an old normal verdict.
Transitions that close admission take effect before their store write;
transitions that open it are persisted first.

The host topology is part of configuration, not an installation assumption.
`shared-daemon` requires a positive reserve for colocated platform and
application services, restricted egress, and ownership-safe cleanup;
`dedicated-daemon` gives Runpool exclusive operational ownership. The mode
changes coexistence policy, not the underlying compromise boundary: in either,
the controller and every job have the authority of root on the host.

The restricted sandbox state is synchronized and copied per launch. Before
admitting a capsule, the controller re-proves the instance uplink and rebuilds
the discovered deny set. This observes networks created by other stacks and
recreates an idle uplink removed by external cleanup without sharing mutable
policy slices between concurrent capsules.

The copy is not the guarantee. A policy pass fans a change out to the gateways
it can enumerate, and a gateway still being created is not among them — so the
launch that created one proves it carries the set in force before its capsule
is authorized to start. That check is where a capsule launched across a
tightening is caught; without it the copy it was handed would confine it for
the whole life of its job, and no later pass would revisit it.

## Further reading

- [Threat model](threat-model.md): what is protected, from whom, and what nothing stops.
- [Records](adr/README.md): each decision that limits the code, with its reason.
- [Operations](operations.md): every procedure of an operator.
