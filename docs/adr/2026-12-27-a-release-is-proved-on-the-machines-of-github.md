# A release is proved on the machines of GitHub

- Date: 2026-12-27

## Status

Accepted.

## Context

What Runpool promises rests on what a real engine and a real kernel do, so a release has to be
judged on machines that have both. It has two images, each for amd64 and for arm64, and its proof is
worth something only when it is about the bytes that are published.

A machine that Rhobuild keeps would hold the proof to one kernel and one engine, on one
architecture. What is on it changes with each update and with each run, a release waits while it is
off, and a job that has every right there is on a machine that the next one uses. GitHub hosts
machines of both architectures and throws each one away after its job. It chooses their Docker, and
that can be replaced by one of an exact version before a suite starts.

## Decision

- **No job waits for a machine that GitHub does not host,** in a release or in any other run.
- **The candidates are built once,** each platform on a machine of its own architecture, so nothing
  is emulated and each program is started where it is for. Each image is pushed once and from then
  on named by the digest that the registry gives, and an index joins its platforms, so one
  reference serves both. The base images are named by the digest of an index too, so the same line
  of a Dockerfile serves both.
- **The same bytes are judged by digest,** pulled with no login as an operator does, on the six
  machines that `tools/cell` names: the oldest engine that version 2 supports and a later one, both
  image stores, amd64 and arm64. Each machine asks its engine what it is, and fails when that is
  not what its name says.
- **What is built is what is proved.** The matrices of `release.yml` name the platforms of a
  release. One enters together with a machine that judges it, and leaves with it: the statement is
  refused when an image or a program is for an architecture that no machine has.
- **The gate of a release is the one of every change,** given the two images. What a change cannot
  have comes after it: the controller of version 1 takes jobs that GitHub sends it for a repository,
  with the same images and the engine that GitHub has on that machine, in an environment that waits
  for a reviewer.
- **A test that was skipped has not passed,** and neither has a suite that ran none. The Docker
  suites, the durability suite, the end-to-end workload and the contract are read test by test.
- **`release.json` is the statement of what was proved.** It names the commit, both digests, the
  engine of each proof and the checksum of each standalone artifact. It is refused when a proof is
  missing or is of something else, or when a standalone program is not the one that the machines
  found in the image. No list of expected facts is kept in the source.
- **A tag alone publishes,** once the environment of the publication is approved. A program first
  compares the statement with the tag, the commit, both digests and those artifacts, so what lacks a
  proof is stopped there too and not only by the order of the jobs. Each index is copied inside the
  registry, which keeps its digest. Nothing is built again.
- **A run by hand is a rehearsal:** it goes the same way under a version that no release has, and
  publishes nothing.
- **The contract with the real GitHub is no gate of a release.** It judges a service that changes
  with no change here, so it runs each week, for a repository and for an organization, and a missing
  value fails it. The statement of a release says how its last run ended.

## Consequences

- A release needs nothing of Rhobuild's to be on, and anybody may read each run that proved it.
- Both architectures have the same Docker suites. The end-to-end workload, the durability suite and
  the drills run on amd64 alone, with an engine whose version is not chosen here.
- No gate of a release uses the scope of an organization.
- No run proves the kernel of another distribution than Ubuntu, or an engine that a distribution
  packaged. The support matrix says so, and `doctor` asks each host what it can do.
- A release rests on GitHub to have a machine free, and on Docker to keep the packages of the exact
  versions.

## Alternatives considered

| Form | Why not |
| --- | --- |
| A machine of Rhobuild's, with its facts frozen in the source | The proof is about one host, which few operators have. Each update of it is a review of a list, and the list says nothing of what the images do |
| Such a machine beside those of GitHub | It is all of the upkeep for one more kernel. If the proof has to have that kernel one day, a virtual machine inside one of GitHub's is tried first |
| The weekly contract as a gate of the release | A fault of GitHub's on that day would stop a correction of Runpool, and the end-to-end workload already uses the real one |
| To build again when the tag is approved | What is published would be other bytes than those that were judged |
