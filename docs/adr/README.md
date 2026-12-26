# Architecture decision records

One record per decision that constrains what the code may do. A record
is written when the decision is made, and amended only by another
record — a superseded ADR keeps its text, because the measurement that
justified it usually still holds even when the remedy does not.

A status is one of four words, and the word alone answers whether the
code has the decision:

| Status | What it says |
| --- | --- |
| `accepted` | Decided, and not built yet |
| `implemented` | Decided, and the code has it |
| `amended` | Stands, and a named part of it was replaced |
| `superseded` | Replaced entirely; the record that replaced it is named |

What replaced a decision, wholly or in part, is a line of its own in the
record rather than prose inside the status — a status that narrates is a
status two readers summarise differently.

| Date | Decision | Status |
| --- | --- | --- |
| 2026-08-11 | [SQLite driver](2026-08-11-sqlite-driver.md) — modernc, pinned and tested on a Linux named volume | superseded |
| 2026-08-11 | [Session conflict](2026-08-11-session-conflict.md) — one session per scale set, and what a conflict means | amended |
| 2026-08-11 | [Shared network namespace](2026-08-11-shared-network-namespace.md) — the runner joins dind rather than attaching itself | amended |
| 2026-08-11 | [Advertised capacity](2026-08-11-advertised-capacity.md) — capacity is a total, not a delta | amended |
| 2026-08-11 | [Capacity floor](2026-08-11-capacity-floor.md) — every binding floored at one | superseded |
| 2026-08-11 | [Repository cache scope](2026-08-11-repository-cache-scope.md) — persistent lanes only where identity binds | implemented |
| 2026-08-11 | [Plain L3 routing is rejected](2026-08-11-network-sandbox-proxy.md) — why an in-bridge gateway cannot forward, and the one path the host's rule leaves open | amended |
| 2026-08-12 | [Docker API client](2026-08-12-docker-api-client.md) — versioned Moby modules behind a live-tested adapter | implemented |
| 2026-08-13 | [Egress is a relay, not a route](2026-08-13-egress-relay.md) — what the host's own `--internal` rule forces, and what it gives; 1.x ships it | superseded |
| 2026-08-13 | [Admission credits](2026-08-13-admission-credits.md) — tier parallelism is shared credit with a rotating discovery credit | implemented |
| 2026-08-14 | [Scheduling and swap semantics](2026-08-14-scheduling-and-swap.md) — optional global parallelism and provider-neutral resource units | implemented |
| 2026-08-17 | [Capsule image substitution](2026-08-17-capsule-image-substitution.md) — a tier may name its capsule, and the capsule declares its protocol | superseded |
| 2026-08-17 | [GitHub App credentials](2026-08-17-github-app-credentials.md) — a deployment authenticates as an App, not only as a person | amended |
| 2026-08-17 | [Job timeout](2026-08-17-job-timeout.md) — the lease ceiling is a backstop above the provider's own maximum | implemented |
| 2026-08-17 | [Multiplatform locks](2026-08-17-multiplatform-locks.md) — a lock records the platforms qualified, not the only one that works | amended |
| 2026-08-17 | [Target hosts and scopes](2026-08-17-target-hosts-and-scopes.md) — any host the protocol serves, at any scope it defines | implemented |
| 2026-08-23 | [The engine port has a name](2026-08-23-the-engine-port-has-a-name.md) — the container engine is a port, and the Moby client is one adapter behind it | amended |
| 2026-08-20 | [The session wait has no deadline](2026-08-20-the-session-wait-has-no-deadline.md) — why giving up costs more than waiting, and what the report says instead | implemented |
| 2026-08-23 | [The launch proves its own gateway](2026-08-23-the-launch-proves-its-own-gateway.md) — a capsule cannot start under a deny set that is not the one in force | implemented |
| 2026-08-27 | [A resolution reaches the writer](2026-08-27-the-resolution-reaches-the-writer.md) — the controller applies operator decisions so resolving one attempt does not stop every tenant's CI | implemented |
| 2026-08-27 | [An adopted capsule is read in its own dictionary](2026-08-27-an-adopted-capsule-is-read-in-its-own-dictionary.md) — a state word is trusted only under the protocol the capsule declares; its exit code is trusted from every version | implemented |
| 2026-08-28 | [The status document is the metrics interface](2026-08-28-the-status-document-is-the-metrics-interface.md) — no endpoint, no exporter; `status --json` is the machine-readable account and the host decides when to look | implemented |
| 2026-08-29 | [A tier's second label is deferred, not refused](2026-08-29-a-tiers-second-label-is-deferred-not-refused.md) — matching is all-of and measured; disjoint labels would make it safe and nothing validates that yet | superseded |
| 2026-08-29 | [Delivery fingerprints name their encoding](2026-08-29-delivery-fingerprints-name-their-encoding.md) — length-prefixed current encoding, exact historical comparison by the row's semantic selector | implemented |
| 2026-09-01 | [Credential file readability is deployment policy](2026-09-01-credential-file-readability-is-deployment-policy.md) — a four-rung ladder from `owner-only` to `ignore-mode-and-owner`, warned above the default | implemented |
| 2026-12-24 | [A raise of the capacity delivers what waited](2026-12-24-a-raise-delivers-what-waited.md) — a job that queued at zero only waits, and zero stays blind | implemented |
| 2026-12-25 | [The tag is the version](2026-12-25-the-tag-is-the-version.md) — Go writes it into the programs, which are compiled once and before the images | implemented |
| 2026-12-25 | [The capsule is built from one image](2026-12-25-the-capsule-is-built-from-one-image.md) — GitHub's runner image brings the engine, and the Dockerfile alone names it | amended |
| 2026-12-25 | [A job asks by an exact name or by labels](2026-12-25-a-job-asks-by-an-exact-name-or-by-labels.md) — a profile has one name that gets it alone, and labels that others may share | accepted |
| 2026-12-25 | [Docker Engine 29 is the one engine of 2.0.0](2026-12-25-docker-engine-29-is-the-one-engine.md) — what each other engine lacks, and what would change the answer | accepted |
| 2026-12-25 | [A job has a closed network of its own, and a gateway that routes](2026-12-25-a-job-has-a-closed-network-and-a-gateway-that-routes.md) — the network of 2.0.0: nothing leaves it but by the gateway, and no proxy is set | amended |
| 2026-12-25 | [A new instance with no migration](2026-12-25-a-new-instance-with-no-migration.md) — 2.0.0 refuses what 1.x left, changes nothing and prints the steps to move | accepted |
| 2026-12-26 | [The state is one file that grows by forms](2026-12-26-the-state-is-one-file-that-grows-by-forms.md) — SQLite by a driver in Go, one move for all that is new, after a copy, and no move back | accepted |
| 2026-12-26 | [The GitHub client is pinned to a commit](2026-12-26-the-github-client-is-pinned-to-a-commit.md) — no release closes a connection that died in silence, and the first one that does ends the exception | implemented |
| 2026-12-26 | [A test is kept for what the program does](2026-12-26-a-test-is-kept-for-what-the-program-does.md) — none judges the repository itself, and whoever reviews a change plants the faults | implemented |
| 2026-12-26 | [One image, and what a job needs is copied into it](2026-12-26-one-image-and-delivery-by-copy.md) — no image for the job, and an `iptables` that is compiled here | accepted |
| 2026-12-26 | [The gateway keeps the count of a job through each policy](2026-12-26-the-gateway-keeps-its-count-through-each-policy.md) — a policy replaces one chain, and what the machine says of long packets passes | accepted |
