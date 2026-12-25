# Docker Engine 29 is the one engine of 2.0.0

**Status:** accepted
**Date:** 2026-12-25

Amends [The container engine is a port](2026-08-23-the-engine-port-has-a-name.md),
in its section on what a second engine would still need.

2.0.0 supports Docker Engine 29, with its daemon as root, on amd64 and arm64.
The floor is 29.10.1, the first release with the last correction to how the
engine copies files into a container,
[GHSA-vfmq-r373-x89f](https://github.com/moby/moby/security/advisories/GHSA-vfmq-r373-x89f).
Below it Runpool warns, and `doctor` and `status` say that the version is not
supported. It is not refused by its number, because a distribution may carry the
corrections under an older one.

The floor rises when an advisory that touches a call of Runpool is corrected. A
new major version enters once the suites pass on it, and one leaves when its
makers stop maintaining it.

## Why

**Version 28 gets no more corrections.** Its makers no longer maintain it, and
the advisories on copying files into a container name no corrected version for
it: [GHSA-rg2x-37c3-w2rh](https://github.com/moby/moby/security/advisories/GHSA-rg2x-37c3-w2rh),
[GHSA-vp62-88p7-qqf5](https://github.com/moby/moby/security/advisories/GHSA-vp62-88p7-qqf5) and
[GHSA-x86f-5xw2-fm2r](https://github.com/moby/moby/security/advisories/GHSA-x86f-5xw2-fm2r).
Two need a program that already runs in the container and one a compressed
archive, and 2.0.0 copies a plain archive before the start, so none of them is
the reason. The reason is that the next one gets no correction either.

**One engine is proved whole.** The promise of a closed network rests on what
an engine does and not only on what its API accepts. Each engine is one more
that every release has to prove on two architectures.

## The other engines

| Engine | Answer | Why | What would change it |
| --- | --- | --- | --- |
| Kiri | Not supported, and a trial is planned | It speaks Docker's API and, by its source, closes an internal network. Nobody has shown a Docker that runs inside it. Its containers end when its daemon does, and it has no option like Docker's `live-restore`. It is public since November 2026 | A trial that passes, a restart of its daemon that a job survives or that is told, two people who both release it, and six months with no advisory of an escape from a container |
| Podman 6 | Later | The closed network has no form in its Docker API, which always turns DNS on and so puts a gateway there. It needs an adapter over its own | Somebody who needs it, and an adapter that passes the same proof and suites |
| Podman 4 and 5 | No | The same, and their Docker API describes a network with no gateway in a form that Docker's own client cannot read | Nothing |
| Rootless Docker or Podman | No | The network and the limits of a job rest on what a daemon as root does | A need, with a design of its own |
| containerd, CRI-O, Kubernetes | No | Each asks Runpool to write what an engine already does | Nothing foreseen |
| Incus | No | It is another product with its own API, and it shares a machine badly with Docker's firewall | Nothing |

Kata Containers, gVisor and Sysbox are not engines but ways to run a container
under one. Which wall a job has is decided apart from this record.

## What follows

- **The port asks for a property and never names a driver.** It asks for a
  network with no address of the host on it, and the adapter alone knows how its
  engine gives one. The section that this record amends said that netavark, which
  Podman uses, has nothing for it. netavark leaves the gateway out of an internal
  network whose DNS is off, so that is no longer the reason.
- The other two needs of that section stand. An engine has to pass real input to
  a program in a container, and it is judged by what it shows and not by its
  version number: Kiri went from reporting 27.5.1 to 28.0.0 in one patch
  release. `serve` proves the network and the limits before it takes a job.
- Nothing is written for an engine that is not in this record.

## What is not verified

What this record says of the other engines was read in their source and in their
pages: Runpool has run on none of them. The host that qualifies a release has
29.7.2 today, so the floor is proved with 2.0.0 and not before.
