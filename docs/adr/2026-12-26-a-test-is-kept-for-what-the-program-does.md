# A test is kept for what the program does

- Date: 2026-12-26

## Status

Accepted. [A release is proved on the machines of GitHub](2026-12-27-a-release-is-proved-on-the-machines-of-github.md)
says where the platforms of a release are named, and what holds a release to them.

## Context

A test costs something in each change: the time that it runs, and its correction when what it looks
at moves. Two groups of tests cost much and serve nobody who uses the program:

- **Tests of the repository itself:** which package imports which, how a file is named, whether two
  texts agree, what a page says, what a workflow asks for. A change of a name or of a sentence has to
  correct them, and what they then tell is that the name changed.
- **Planted faults:** a list of changes of the code, each with the one test that has to fail for it,
  that every call plants again. An entry shows that a test looked at a line on the day that it was
  written. Each move of the code moves the entry, and a new line has none until somebody thinks of
  it.

With both, a call of `go tool check` took close to twice as long.

## Decision

- **A test is kept for what the program does for whoever uses it,** and neither group is.
- **One that reads the tree stays when a user would lose something without it and nothing else would
  tell:** a secret that is kept as plain text, tables of a published store that change under their
  number, a deployment that ends the controller in the middle of its shutdown.
- **Whoever reviews a change looks instead.** He breaks its code in a copy and sees that a test
  fails, and he reads what no test tells.
- **The contributor's guide says how to work by it,** in
  [What a test is kept for](../../CONTRIBUTING.md#what-a-test-is-kept-for): where a test stands, and
  what the reviewer reads.

## Consequences

- No program tells that a later change made a test weaker, that a core package imports an adapter, or
  that a page names what is gone. The review sees it, or nobody does.
- Two rules stand with no test of their own: a release has the platforms that the program names, and
  only the adapter knows the client of the engine, as
  [the engine is a port with one adapter](2026-12-26-the-engine-is-a-port-with-one-adapter.md) says.

## Alternatives considered

- **To keep the faults and run them once a week.** They would still move with each change of the
  code, and tell of a weak test days after it landed.
- **A floor for the coverage.** It counts the lines that a test runs, and not those that it looks at.
- **A linter for the imports.** It is one line of settings for each rule. It can come when a review
  misses one.
