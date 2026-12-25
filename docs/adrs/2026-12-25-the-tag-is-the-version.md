# The tag is the version, and Go writes it into the programs

**Status:** implemented
**Date:** 2026-12-25

## Context

The release handed the version to the linker, and the workflow asked the
program afterwards for what it had just been told: four commands in two files
had to say the same thing. The commit and its date came from Go, which records
them on its own, so one report had two origins.

What ships was also compiled in three places: the standalone download by the
runner's Go, and the program of each of the two images by a Go of its own. The
controller of the image had no commit, because the history never enters an
image build, and nothing compared it with the download.

Since 1.24 Go writes the tag of the commit into a program as its version. From
the second major version on it does so only when the path of the module ends in
that version, which this module's does.

## Decision

- **The tag of the commit is the only place that holds the version.** Go reads
  it, `internal/version` reads it back, and everything that states a version
  asks that package. A commit with no tag has the version that Go makes from
  its date and its hash, and `+dirty` ends that of a changed tree.
- **`version --check-release TAG` compares the whole version with the tag.** A
  version of the right form is not enough: a changed tree has one too.
- **The programs are compiled before the images,** by `go run ./build`, which
  is the only command that compiles what ships. The Dockerfiles copy the
  result, so the image, the download and what the tests ran are of one Go.
- The capsule that a controller launches is still handed to the linker. It is
  the digest of an image that exists only once this commit has been built, so
  no history can hold it.

A file with the version would be a second copy of the tag, to be kept equal by
hand. Filling it in at build time is the most common form, and it is the one
that this replaces: the build can be told something that the commit is not.

## Consequences

- A build needs the history of the source. One of a source archive, which has
  none, calls itself `(devel)`, and `--check-release` refuses it.
- A file that a workflow writes into the tree before it builds marks the program
  as changed, and `--check-release` refuses it. What a workflow writes before
  it builds goes where git ignores it, such as under `dist/`.
- The release's rehearsal tags its own checkout, and pushes nothing.
- The third major version starts with the path of the module: a tag `v3.0.0` on
  this path is one that Go does not take.
