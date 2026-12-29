# One image, and what a job needs is copied into it

- Date: 2026-12-26

## Status

Accepted. In version 2 it takes the place of
[An operator may name the capsule image, and the capsule declares its protocol](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-17-capsule-image-substitution.md),
and [the image of the capsule](2026-12-25-the-capsule-is-built-from-one-image.md) is not published.

## Context

A job of version 2 runs in GitHub's own runner image, or in one of the operator's, by its digest.
Three things have to be in that container before the job starts, and neither image has them: a
program that starts the runner and watches it, an `iptables` for the Docker inside, and the
operator's files. The gateway of a job needs the first two as well.

GitHub's image has no `iptables`. Docker calls that program, and none of its other forms goes
without a program of that family.

## Decision

- **Runpool publishes one image,** for amd64 and arm64. It has the controller, `runpool`; the
  helper, `runpool-helper`; one static `iptables` in `/runpool-tools`; and the licence of each part.
- **It has no image for a job.** The controller copies the helper and `iptables` from its own files
  into the container of the job, before that starts and never after. The gateway starts from the
  image of the controller, with the helper as its program.
- **The helper is a program apart** and links no module of another author, since it runs beside
  steps that nobody has judged.
- **`iptables` is compiled here,** from the releases of its authors, by their checksums, against
  musl. It is one file that asks its machine for no library, so it runs in any image.
- **The base is distroless,** with no shell and no package manager, by its digest.
- **The image is the only way to run Runpool.** No program is published alone.

## Consequences

- An image of an operator needs nothing of Runpool in it, and a new version of Runpool changes no
  image of his.
- The controller, the helper and `iptables` always come from one commit, and cannot differ.
- `iptables` is under the GPL. A release gives its exact sources and the recipe with the image, and
  the terms of Runpool's own code stay the same.
- A correction of `iptables`, or of its libraries, is ours to bring: no distribution does it.
- The same commit gives the same bytes on any machine, so anybody can compare a published image
  with one that he makes.

## Alternatives considered

| Form | Why not |
| --- | --- |
| A second image, with the runner and `iptables` | One more image to build, scan and match with the first, and an operator would build his own again at each version |
| One image for the controller and for the job | What a job runs in would hold the program that uses Docker's socket |
| One program for everything | A job would have beside it every module that the controller links |
| The `iptables` of a distribution | It asks for the libraries of that distribution, which the image of a job may not have |
| A program on the host, with no container | Who may use Docker's socket is root on its machine already, so it is no safer, and it is a second way to install |
