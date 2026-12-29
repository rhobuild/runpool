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

- **`internal/migration` has all of this:** the names of 1.x, the steps, and the translation. What opens
  the volume or reads the configuration has to ask it first, no other place of 2.0.0 writes them again,
  and the folder leaves whole with 3.0.0.
- **This is for the step from 1.x alone.** A later version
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
