# The tag is the version, and Go writes it into the programs

- Date: 2026-12-25

## Status

Superseded by
[A program states the tag of its commit, which Go writes into it](2026-12-29-a-program-states-the-tag-of-its-commit.md).

## Context

A version that a workflow hands to the linker can be another one than that of the source, and the
program only repeats what it was told. Go records the commit and its date on its own, so one report
would have two origins.

Since 1.24 Go writes the tag of the commit into a program as its version. From the second major
version on it does so only when the path of the module ends in that version, which this module's
does.

The history of the source never enters the build of an image. So a program that is compiled there
does not know its commit, and nothing compares it with one that another Go compiled elsewhere.

## Decision

- **The tag of the commit is the only place that holds the version.** Go reads it,
  `internal/version` reads it back, and everything that states a version asks that package. A commit
  with no tag has the version that Go makes from its date and its hash, and `+dirty` ends that of a
  changed tree.
- **`version --check-release TAG` compares the whole version with the tag.** A version of the right
  form is not enough: a changed tree has one too.
- **The programs are compiled before the images,** by `go run ./tools/build`, which is the only
  command that compiles what ships. The images copy the result, so all that ships and what the tests
  ran are of one Go.
- **Version 1 hands one thing to the linker,** the digest of the capsule that its controller
  launches. That image exists only once the commit has been built, so no history can hold it.

## Consequences

- A build needs the history of the source. One of a source archive, which has none, calls itself
  `(devel)`, and `--check-release` refuses it.
- A file that a workflow writes into the tree before it builds marks the program as changed, and
  `--check-release` refuses it. What a workflow writes before it builds goes where git ignores it,
  such as under `dist/`.
- A rehearsal of the release tags its own checkout, and never pushes that tag.
- The third major version starts with the path of the module: a tag `v3.0.0` on this path is one that
  Go does not take.

## Alternatives considered

- **A file with the version.** It would be a second copy of the tag, to be kept equal by hand.
- **To fill it in at build time,** which is the most common form. The build can then be told
  something that the commit is not.
