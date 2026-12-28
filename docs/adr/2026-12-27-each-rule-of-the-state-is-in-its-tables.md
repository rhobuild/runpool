# Each rule of the state is in its tables

- Date: 2026-12-27

## Status

Accepted.

## Context

[The state is one file of SQLite](2026-12-26-the-state-is-one-file-that-grows-by-forms.md), and only
`internal/state` writes in it. A row that contradicts itself is read by every part of the controller,
long after the fault that wrote it: a runner with no end holds its room for ever, and a scale set that
points at no target is in no list and stays at GitHub. The history has to say whose each runner was
for months after its scale set is gone. Somebody may also open the file with another program, with
nothing beside it to read.

## Decision

- **What a row may not say is a `CHECK` of its table, with a name.** The tests break each thing that a
  rule asks for, by itself.
- **A call of `internal/state` refuses first, with an ordinary error,** after which its transaction may
  go on. The `CHECK` is the last defence, and ends the transaction.
- **No rule compares two moments,** since the clock of a machine may be put back. A rule asks only
  whether a moment is there.
- **What needs two tables is a key, or is held by the calls.** SQLite judges a key only as it writes,
  and only for a program that asks for it, and `integrity_check` does not look at keys. So the
  controller has it judge every key at its start, and a row that points at none is damage.
- **What a scale set takes jobs from has a row of its own,** known by the id of GitHub, or by its slug
  when it is an enterprise, of which GitHub gives none. Its URL changes there for all that is of it.
- **A scale set stays as `retired` until its last runner is forgotten.** No call writes in it, and what
  is wanted again is another row. The targets that nothing is of go after it.
- **The ids of scale sets and of runners are counted in `host`.** The name of a scale set has its id, so
  the id is known before the row is made.
- **The query of each runner, scale set and cache volume has its plan in a test,** so that none begins
  to read the whole history.
- **What a reader of the file needs is in the comments inside each table,** which SQLite keeps and
  `.schema` prints.

## Consequences

- A new state, or a new thing that a row says, changes its rules in the form of the version that
  brings it. SQLite changes a `CHECK` by making the table again.
- A change that would leave what a rule refuses fails whole. So a rule asks for nothing that a step in
  its right order may lack for a moment.
- The answers of GitHub that come most often, that a session is alive and how many jobs a set has,
  touch no index, so each writes one page.

## Alternatives considered

| Form | Why not |
| --- | --- |
| The rules in Go alone | They hold for the calls that were thought of. A fault in one of them is found by who reads the row, and not by who wrote it |
| To delete the scale set and keep its name in each runner | The name does not say the target, and the same fact is then in as many rows as runners |
| `AUTOINCREMENT` | It gives the id as it writes the row, whose name needs it before |
| A table of the versions of the runner, for their end of life | It would have a few rows. One statement writes the date in each image that has the version |
| The target in each row that is of it | Another name of a repository would have to be written in each, and one that is missed is another repository |
