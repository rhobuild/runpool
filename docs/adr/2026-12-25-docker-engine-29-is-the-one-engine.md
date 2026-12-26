# Docker Engine 29 is the one engine of 2.0.0

- Date: 2026-12-25

## Status

Accepted.

## Context

[The engine is a port with one adapter](2026-12-26-the-engine-is-a-port-with-one-adapter.md), so
more than one engine could stand behind it. The promise of a closed network rests on what an engine
does and not only on what its API accepts. So each engine is one more that every release has to
prove on two architectures.

Docker Engine 28 gets no more corrections. Its makers no longer maintain it, and three advisories on
copying files into a container name no corrected version for it:
[GHSA-rg2x-37c3-w2rh](https://github.com/moby/moby/security/advisories/GHSA-rg2x-37c3-w2rh),
[GHSA-vp62-88p7-qqf5](https://github.com/moby/moby/security/advisories/GHSA-vp62-88p7-qqf5) and
[GHSA-x86f-5xw2-fm2r](https://github.com/moby/moby/security/advisories/GHSA-x86f-5xw2-fm2r).
Two need a program that already runs in the container and one a compressed archive, and the port
copies a plain archive before the start. So none of them is the reason to leave it: the reason is
that the next one gets no correction either.

## Decision

- **2.0.0 supports Docker Engine 29,** with its daemon as root, on amd64 and arm64.
- **The floor is 29.10.1,** the first release with the last correction to how the engine copies
  files into a container,
  [GHSA-vfmq-r373-x89f](https://github.com/moby/moby/security/advisories/GHSA-vfmq-r373-x89f).
- **An older one is told, and not refused by its number,** because a distribution may carry the
  corrections under it. The facts that the port gives of an engine say whether it is supported and
  which version is the floor, for a warning, `doctor` and `status`.
- **The floor rises** when an advisory that touches a call of Runpool is corrected.
- **A new major version enters** once the suites pass on it, and one leaves when its makers stop
  maintaining it.
- **An engine is judged by what it shows.** `serve` proves the network and the limits before it
  takes a job. A version number proves neither: Kiri, another engine that speaks Docker's API, went
  from reporting 27.5.1 to 28.0.0 in one patch release.
- **Nothing is written for an engine that is not in this record.**

## Consequences

- Each change runs the suites of the engine on the floor and on a later release, on both
  architectures. `tools/cell` names those machines, and a test holds its oldest engine to the floor.
- The code has no branch for another engine.

## Alternatives considered

What is said here of the other engines comes from their source and their pages, and not from a run.

| Engine | Answer | Why | What would change it |
| --- | --- | --- | --- |
| Podman 6 | Later | The closed network has no form in its Docker API, which always turns DNS on and so puts a gateway there. Its own network, netavark, leaves the gateway out when DNS is off, so it needs an adapter over its own API | Somebody who needs it, and an adapter that passes the same proof and suites |
| Podman 4 and 5 | No | The same, and their Docker API describes a network with no gateway in a form that Docker's own client cannot read | Nothing |
| Rootless Docker or Podman | No | The network and the limits of a job rest on what a daemon as root does | A need, with a design of its own |
| containerd, CRI-O, Kubernetes | No | Each asks Runpool to write what an engine already does | Nothing foreseen |
| Incus | No | It is another product with its own API, and it shares a machine badly with Docker's firewall | Nothing |

Kata Containers, gVisor and Sysbox are not engines but ways to run a container under one. Which wall
a job has is not part of this record.
