# A test is kept for what the program does

**Status:** implemented
**Date:** 2026-12-26

Amends two records, whose rules stand and have no test:

- [The container engine is a port](2026-08-23-the-engine-port-has-a-name.md): nothing
  confines the SDK of the engine to its adapter.
- [The capsule is built from one image](2026-12-25-the-capsule-is-built-from-one-image.md):
  nothing holds the release to the platforms of `internal/platform`.

A test of this repository is kept for what the program does for whoever uses it, and
stands beside the code that it judges. The suites that need an engine, GitHub or a disk
of their own are in `test/`. The programs that check, build and publish the tree have
tests of what they do.

Two groups are not kept:

- **Tests of the repository itself:** which package imports which, how a file is named,
  whether two texts agree, what a page says, what a workflow asks for.
- **Planted faults:** a list of changes of the code, each with the one test that has to
  fail for it, that every call plants again.

A test that reads the tree stays when a user would lose something without it and nothing
else would tell: a secret that is kept as plain text, tables of a published store that
change under their number, a deployment that ends the controller in the middle of its
shutdown.

## Why

**They cost each change, and serve none of its users.** The two groups had more than
14,000 lines, and the faults were the longest part of `go tool check`: without them and
those tests a call on a Mac went from 3m36s to 1m54s. A change of a name or of a sentence
had to correct them, and what they then told was that the name had changed.

**A list of faults ages with its code.** It shows that a test looked at a line on the day
that the fault was written. Each move of the code moves the entry, and a new line has none
until somebody thinks of it.

## Who looks instead

- Whoever reviews a change breaks its code in a copy and sees that a test fails.
- He reads the imports, the names and the pages that it touches, and what a change of a
  workflow leaves unread, by [the page of the checks](../maintainers/ci.md#what-a-merge-waits-for).
- A tool tells what it can: the linter, `actionlint`, `shellcheck` and `zizmor`.

## What is given up

Nothing says by itself that:

- a later change made a test weaker;
- a core package began to import an adapter;
- a page names a path or a number that is gone, or that a link of it is dead;
- a workflow leaves a result unread, publishes what was not proved, or leaves out a
  platform;
- an image is built from a base with no digest, or Dependabot does not read a module;
- the exceptions of `.golangci.yml` grew, or a compiled file came in.

## Considered

- **To keep the faults and run them once a week.** They would still move with each change
  of the code, and tell of a weak test days after it landed.
- **A floor for the coverage.** It counts the lines that a test runs, and not those that it
  looks at.
- **A linter for the imports.** It is one line of settings for each rule. It can come when
  a review misses one.
