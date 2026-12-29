# A new instance, and a configuration that is translated

- Date: 2026-12-28

## Status

Accepted.

## Context

**What the store of 1.x holds is work in flight, in a model that 2.0.0 does not have.** 1.x keeps
deliveries, attempts and leases, and 2.0.0 keeps runners. A migration would have to say how each job
that had not ended did end, and some of those are for a person to decide. A wrong answer loses a job
or runs it twice.

**To begin empty beside the old state would leave things with no owner.** The containers, networks
and caches of 1.x, and its scale sets at GitHub, belong to an instance that its store alone knows.

**A configuration has no work in it, and its 52 fields have a meaning that can be written down.** Some
words stayed and say another thing: a history of zero kept everything, and now it keeps nothing. Whoever
writes the new file by hand has to know each of those.

## Decision

2.0.0 begins with a state of its own, and takes nothing from the one of 1.x. It knows the state volume
and the configuration of 1.x when it meets them, refuses both with nothing changed, and prints the
steps: the operator takes 1.x out with its own `uninstall`, has `runpool migrate` write the new
configuration, and starts 2.0.0 on an empty volume.

### What is refused

- **The volume is told by the name of a file, before anything is opened or made in it:** `runpool.db`
  is the store of 1.x, and `state.db` that of 2.0.0. So the volume stays as it was, and 1.x can still
  be started on it. A store that is empty, or that nobody can read, is refused as well. A folder that
  cannot be looked at is an error, and never a new volume.
- **The configuration is told by its `apiVersion`,** since both versions name the file `config.yaml`.
  That of 1.x is `runpool.rhobuild.com/v1`. Any other one that 2.0.0 does not know is a wrong file, and
  not one of 1.x.
- **The steps are those that suit the volume, and none takes away a store of 2.0.0.** When the
  configuration is of 1.x and the volume has only the store of 2.0.0, the file of 2.0.0 goes back and
  nothing is taken out. When the volume has both stores, the steps remove the files of 1.x, and never
  the volume.
- **The compose file of 2.0.0 keeps the name of the project, `runpool`, and that of the volume,
  `runpool-state`,** or 2.0.0 would meet an empty volume and start beside what 1.x left. A platform that
  gives the project a name of its own has to keep that name too. That file names its own image, and does
  not read `RUNPOOL_IMAGE`, which the first step puts back to that of 1.x.

### What is translated

- **`runpool migrate` writes the configuration of 2.0.0 on standard output, and nothing else there.** On
  standard error it says what a person has to look at, by the lines of the old file, and names each field
  that has no place, with the reason. It changes no file, asks nobody, and reads neither a secret nor a
  file that the configuration names.
- **What a job got before, it gets by the same words.** A tier becomes a profile for each word by which
  its jobs asked for it. A word that two tiers had, or that other runners have too, is a label. One that
  2.0.0 takes for no profile is told, with the word that takes its place. With `unsafe-open-egress` a job had
  the whole of its tier, so its profile has the room of a gateway more.
- **What 1.x had by itself is written,** also where a zero stood for it, so no default of 2.0.0 takes its
  place. A size or a time that 2.0.0 does not take becomes the nearest one that it takes, and is told, but
  for a part of a second, which becomes a whole one.
- **What the step opens or closes is told.** No range of `allowPrivateCIDRs` opens the machine itself, which
  [needs an entry of its own](2026-12-27-one-option-opens-private-networks-and-never-the-machine.md), and
  `unsafeFilePermissions` accepts a file of any mode. No entry lets in a public repository until a person
  writes that it does, since the command asks nobody whether one is.
- **A secret has a file.** One that came from a variable gets the path of a file, and the command says how
  to make that file. No secret is printed, and no refusal repeats a text of the file.
- **A file that is not read for certain is refused whole,** with all that is wrong in it: a tag, an anchor,
  a merge key, another encoding, a field that 1.x does not have, or a value that is none of its field. Once each
  value is right, so is one that 1.x refuses and that would lose a part on the way: two entries with one id, an
  entry that no target names, or a secret with two places.
- **2.0.0 judges the new file by its own reader.** The command ends with 0 when that one takes it, and with
  1 when a person has to correct something first. The file is written in both cases.

### Where it is

- **`internal/migration` knows what an older version left on a machine, and gives the steps.** It looks at
  names alone. `internal/state` asks it before it opens a volume, and `internal/config` before it says what
  is wrong with a file, so no caller has to remember it.
- **`internal/migration/translate` finds which version a configuration is of, by its `apiVersion`,** and has
  the new file judged by the reader of this version. Each older version has a package below it, named as its
  `apiVersion` ends: `translate/v1` has the fields of 1.x, how it reads each one, and the tests of both.
- **The two are apart because the configuration stands between them:** it asks the first, and the second
  asks it.
- **An older version is translated straight to the current one.** Through a version between the two, a notice
  would have the lines of a file that nobody wrote.
- **What is of one version stays in its package until a second one needs it.** 1.x takes an empty key, and in
  most fields a zero, for a field that is not there, and 2.0.0 does not, so the reader of one is wrong for the
  other.
- **A field whose meaning changes gets another name in `config.File`,** also when the file keeps its word. A
  translation that fills it does not compile then until somebody has looked at it. Neither the compiler nor
  the reader of the new file sees that a zero says another thing.
- **3.0.0 translates from 2.x alone, and `translate/v1` leaves whole,** with what other packages give to it
  alone, as `egress.Without` and `capsule.Gateway`. Whoever has 1.x goes through the last 2.x.
- **What tells 1.x stays when its translation leaves:** the name of its store, its `apiVersion`, and the
  variables by which it finds its file, its state or its target. Without them a later version would take that
  machine for a new one, and start beside things that have no owner.
- **`doctor` also finds 1.x, by the labels of what it left in Docker,** which only the engine can list.
- **Only 1.x needs a new instance.** A later version
  [moves the state of 2.0.0 forward](2026-12-26-the-state-is-one-file-that-grows-by-forms.md).

## Consequences

- The history of 1.x leaves with its `uninstall`. Whoever wants it saves the volume before, which is one
  of the steps, and 2.0.0 does not read what was saved. The caches fill again with the first jobs.
- No job that runs has to be cut: the controller of 1.x stops first and takes no other, and the steps wait
  for those that run before they remove anything. A job that 1.x took and did not begin leaves with its
  records, and may have to be run again.
- A tier that was asked for by several words has as many profiles of one size, and whoever wants one alone
  joins them by hand.
- The comments of the old file do not come to the new one.
- A change of the configuration also changes each translation that is still kept.

## Alternatives considered

| Form | Why not |
| --- | --- |
| To bring the history alone | Its rows speak of attempts and leases, so `status` would need the words of both models, for records that an archive keeps as well |
| To take over the scale sets | 2.0.0 names them in another way, so each one would be made again in any case |
| A command of 2.0.0 that takes 1.x out | It would be the `uninstall` of 1.x written a second time, with its store and its model, to run once on each machine |
| To start from a configuration of 1.x as it is | What changed its meaning would do so in silence, and both forms would have to be read for as long as 2.x lives |
| A list of what changes, and the new file by hand | Each operator would do by hand, once, what one program does the same way every time |
| To write over the old file | 1.x may have to be started again, and it reads that file |
| One profile for a tier, with its other words as labels | The set of an organization would take jobs of a repository that has a target of its own, and they would not find its cache |
| Detection and translation of a version in one package | The configuration asks the first and the second gives a configuration: a cycle |
| A chain, from each version to the next | A notice would have the lines of a file between, and the types of each version would be kept for ever |
| One reader and one writer for every older version | 1.x takes a zero for a silence in most fields and 2.0.0 does not, and the text for 1.x has no line for some of what 2.0.0 reads, such as the image of a profile |
| The callers ask what 1.x left, and the configuration and the state do not | A new caller could forget it, and nobody would be told of the variables of 1.x |
