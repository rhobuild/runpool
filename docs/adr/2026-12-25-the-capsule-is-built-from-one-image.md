# The capsule is built from one image, named in its Dockerfile alone

**Status:** amended
**Date:** 2026-12-25
**Amended by:** [A test is kept for what the program does](2026-12-26-a-test-is-kept-for-what-the-program-does.md), in the test that held the release to the platforms
**Amended by:** [One image, and what a job needs is copied into it](2026-12-26-one-image-and-delivery-by-copy.md), in the capsule, which 2.0.0 does not publish
**Amended by:** [A release is proved on the machines of GitHub](2026-12-27-a-release-is-proved-on-the-machines-of-github.md), in where the platforms of a release are named

## Context

The capsule was built from two images: GitHub's runner, and Docker's `dind`,
from which it copied the engine. A person kept the pair in step, and the two
digests were written three times: in the Dockerfile, in `images.lock.json`, and
in a copy of that file inside the controller, which parsed it at each start and
used none of it.

So no update of a bot could pass, since it changes the Dockerfile alone. Nor
could an engine past 29.7.2: the later `dind` images leave out containerd,
which the Dockerfile copied from there.

The runner image has the engine already. In 2.337.0, `dockerd`, `docker`,
`containerd`, its shim, `runc`, `ctr`, `docker-init` and `docker-proxy` are the
same bytes as those of `docker:29.7.2-dind`, on amd64 and on arm64.

## Decision

- **The capsule has one base, GitHub's runner image,** and uses the engine that
  comes in it.
- **The `FROM` line of each Dockerfile is the only place that names a base,** by
  its tag and its digest. What else needs one reads it from there.
- `images.lock.json` leaves, with the package that read it and the command that
  asked the registry about it on each pull request. The platforms of a release
  are those of `internal/platform`, and a test holds the release to them.

## Consequences

- An update of the runner is one line, which the bot writes, and the suites that
  run a capsule judge it on its pull request.
- The engine inside a capsule moves when GitHub moves it. A fix of the engine
  arrives with a release of the runner, and cannot be taken on its own. A tier
  that needs another engine names its own image (`tiers[].capsuleImage`).
- When a tag comes to name another image, the bot proposes the new digest, and
  no check of an unrelated change fails for it.
- A base that stops publishing an architecture is found when the release builds
  for it, and no longer on the pull request that takes that base.
