# The page of status is the document in words

- Date: 2026-12-29

## Status

Accepted.

## Context

`runpool status` answers programs, with [one document](2026-12-28-one-document-says-how-an-instance-is.md) and with one
line for each thing that needs a person. That person comes afterwards, often for the first time and because something is
wrong. He asks what to do, and then how the machine is. Some of what he reads was written by a job, which names itself
and is root in its capsule.

## Decision

- **`runpool status`, with no option, prints a page for a person,** and ends with 0 whatever it says, as `--json` does.
- **The page is made from the document of `--json` and from nothing else,** so the two cannot say different things. What
  the document has as `null` is a word on the page.
- **What needs a person comes first, with what to do about it.** After it come the controller, the machine, the
  addresses, the runners, the images and the last jobs. What was told once is not told again further down.
- **What to do is written beside the codes, and only the page has it.** A program knows a thing by its code.
- **Its words and its form may change at any time.** A program reads `--json`.
- **It leaves out the cache volumes and the loops of the controller,** which mean something to a person only when one of
  them is wrong, and then it is among what needs him.
- **A line has 80 columns at most,** but for a single word that is longer, which stays whole so that it can be copied.
- **Each text is quoted before it is laid out,** the ends of its lines too, so only the page ends a line. One that goes
  on in another line stands further in there, so no job writes a line that looks like the next one of Runpool. What the
  command prints is quoted once more as it leaves, but for the ends of the lines.

## Consequences

- A new code says what to do in `ToDo`, or the page tells it without that.
- The mode of isolation on the page is that of the last check, as in the document. The engine is named beside the check
  only while jobs may begin: otherwise the check may be of an engine that was there before.
- With 50 jobs the page is longer than a terminal, and what needs a person is at its top.
- Width is counted by characters, so a line with those that take two columns is wider. A terminal goes on with it at its
  left edge, as with a word that is longer than its width, and a job may have chosen what stands there. All that a job
  named is below what needs a person.

## Alternatives considered

| Form | Why not |
| --- | --- |
| A page made from the state | It could say something else than the document, and each change would be made twice |
| The last jobs first, as whoever looks at a terminal sees its end | A person who sends the page on, or reads it through a pager, begins at the top |
| A table with columns | An address, a label or a name of a job is longer than any column that fits in 80 |
| What to do as a field of the document | A program would show or compare words that change |
| Colours | They say nothing in a file, in a log or to whoever does not see them, and they need to know the terminal |
