# A program states the tag of its commit, which Go writes into it

- Date: 2026-12-29

## Status

Accepted. It takes the place of
[The tag is the version, and Go writes it into the programs](2026-12-25-the-tag-is-the-version.md).

## Context

A version that a workflow hands to the linker can be another one than that of the source, and the
program only repeats what it was told. Go records the commit and its date on its own, so one report
would have two origins.

Go writes the tag of the commit into a program as its version. From the second major version on it
does so only when the path of the module ends in that version, which this module's does.

The history of the source never enters the build of the image. So a program that is compiled there
does not know its commit, and nothing compares it with one that another Go compiled elsewhere.

## Decision

- **The tag of the commit is the only place that holds the version.** Go reads it,
  `internal/version` reads it back, and everything that states a version asks that package: the
  option `--version`, `status --json`, the log and the calls to GitHub. A commit with no tag has the
  version that Go makes from its date and its hash, and `+dirty` ends that of a changed tree.
- **`runpool --version` is one line for a person,** with the version, the commit, the system and the
  architecture. A program that needs the version reads it in `status --json`.
- **No command compares the program with a tag.** The program cannot know which release it was meant
  to be. Whoever publishes has to compare the version whole: one of the right form is not enough,
  since a changed tree has one too.
- **The programs are compiled before the image,** by `go run ./tools/build`, which is the only
  command that compiles what ships. The image copies the result, so all that ships and what the tests
  ran are of one Go. What the image says of its version and its commit is read from its programs, and
  all of them have to be of one commit.
- **Nothing that a program is told of itself goes by the linker.** What another part of a release has
  to be, such as GitHub's image of the runner, is in the source by its digest.

## Consequences

- A build needs git and the history of the source, and fails where git is missing. From a source
  archive, which has no history, a program calls its commit `unknown`, and no image is made of it.
- A file that a workflow writes into the tree before it builds marks the program as changed. What a
  workflow writes before it builds goes where git ignores it, such as under `dist/`.
- A rehearsal of the release tags its own checkout, and never pushes that tag.
- The third major version starts with the path of the module: a tag `v3.0.0` on this path is one that
  Go does not take.

## Alternatives considered

- **A file with the version.** It would be a second copy of the tag, to be kept equal by hand.
- **To fill it in at build time,** which is the most common form. The build can then be told
  something that the commit is not.
