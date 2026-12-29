# One document says how an instance is

- Date: 2026-12-28

## Status

Accepted. It replaces [The status document is the metrics interface](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-28-the-status-document-is-the-metrics-interface.md)
in version 2.

## Context

Programs ask how a machine with Runpool is: one that draws it, one that keeps it, one that compares many.
Whoever wrote such a program has it for years, on versions of Runpool that change below it.

Everything that they may ask is in the state and in the configuration, from which
[status answers](2026-12-28-status-answers-from-the-state-and-the-configuration.md) while the container engine
and GitHub do not. How long jobs wait and run, and how they end, GitHub has of all of them.

## Decision

- **`runpool status --json` prints one document, and there is no port, no socket and no file of metrics.**
- **Its schema is published,** in [`docs/status-v3.schema.json`](../status-v3.schema.json), with what
  each field means, and a test holds the answer to it.
- **It says its version, which is 3.** A field more keeps it, and so does a new word where the schema does not
  list them all: a code, why a runner was stopped, a mode of isolation, the name of a loop. A field that
  leaves, a meaning that changes or a new state makes version 4. So the schema names each state, leaves those
  words open, and refuses no field that it does not know.
- **What is not known is `null`, and never 0, empty or false,** and so is what is not there. A list is never
  `null`: it is empty.
- **It has what needs a person, by the same judgement as `--check`,** and ends with 0 whatever it says. The
  code of the command says whether there is a document. A damaged state gives none, wherever the damage is:
  what it has lost would read as what is not there.
- **Of the jobs that are over it has the last 50 and how many the state has.** The state keeps each for
  `history.maxAge`, so there may be 90,000.
- **A number of the machine is in the unit in which the container engine counts it:** billionths of a processor,
  and bytes. So one processor and a half is a whole number.
- **What a terminal would obey is written by its number, as JSON allows,** since jobs name themselves.

## Consequences

- A program that keeps metrics runs the command and reads the document, by the way that it has to that machine
  already.
- The document has some names as the state has them. The test of the schema goes over each word that the tables
  of the state allow, so it fails when one changes, leaves or is new there, and nobody changes the document
  without knowing it.
- Each document reads the whole state, to know that it is not damaged. One with 90,000 jobs is a file of 29 MB,
  and is judged in 0.2 seconds while the system has it in memory.
- What the configuration gives, such as the reserve and how many runners more fit, is of the file as it is now.
  The controller that runs may go on by an older one, and the document cannot say so.

## Alternatives considered

| Form | Why not |
| --- | --- |
| An endpoint for metrics | A port on the machine that has to be protected from the jobs that run there, for what a command already gives |
| A file of metrics in the volume of the state | Who reads it needs the volume, with the state and what is in it |
| To send them to a collector | It needs credentials, a queue for when that one is away, and the choice of one |
| All the jobs of the history | A document of many megabytes, for what GitHub has already |
| A schema that refuses other fields | Each field that comes later would break a reader |
| An empty text or 0 for what is not known | A machine that nobody measured would read as one that is full |
