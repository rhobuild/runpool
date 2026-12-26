# A new instance with no migration

**Status:** accepted
**Date:** 2026-12-25

2.0.0 begins with a state of its own, and takes nothing from the one of 1.x. It
knows the state volume and the configuration of 1.x when it meets them, refuses
both with nothing changed, and prints the steps: the operator takes 1.x out with
its own `uninstall`, and starts 2.0.0 on an empty volume.

## Why

**What the store of 1.x holds is work in flight, in a model that 2.0.0 does not
have.** 1.x keeps deliveries, attempts and leases, and 2.0.0 keeps runners. A
migration would have to say how each job that had not ended did end, and 1.x
itself leaves some of those for a person to decide. A wrong answer loses a job
or runs it twice.

**To begin empty beside the old state would leave things with no owner.** The
containers, networks and caches of 1.x, and its scale sets at GitHub, belong to
an instance that its store alone knows. Its `uninstall` asks that store what to
remove, and 2.0.0 could only guess which of what it finds is whose.

## How 1.x is told

| | 1.x | 2.0.0 |
| --- | --- | --- |
| The store in the state volume | `runpool.db` | `state.db` |
| `apiVersion` in the configuration | `runpool.rhobuild.com/v1` | Another |

- **The volume is told by the name of a file, before anything is opened or
  made in it.** So the volume of 1.x stays as it was, byte for byte, and 1.x can
  still be started on it. A store that is empty, or that nobody can read, is
  refused as well. A folder that cannot be looked at is an error, and never a new
  volume.
- **The configuration is told by its text,** since both versions name the file
  `config.yaml`. It is read and never written. Any other `apiVersion` that 2.0.0
  does not know is a wrong file, and not one of 1.x. The steps that it gives are
  those that suit the volume: when only the store of 2.0.0 is there, the file of
  2.0.0 goes back and nothing is taken out.
- **Both stores in one volume** mean that 1.x was started on a volume of 2.0.0.
  That is refused too. The steps then remove the files of 1.x, and never the
  volume.

## What follows

- One package holds the two names and the steps. The store and the reader of the
  configuration ask it first, and no other place writes them again.
- **The compose file of 2.0.0 keeps the name of the project, `runpool`, and that
  of the volume, `runpool-state`.** Docker's name for the volume is made of the
  two. With another one 2.0.0 would meet an empty volume, refuse nothing, and
  start beside what 1.x left. A platform that gives the project a name of its own
  has to keep that name too.
- **It names its own image, and does not read `RUNPOOL_IMAGE`.** The first step
  puts that variable back to the image of 1.x, and no later one changes it.
- The history of 1.x leaves with its `uninstall`. Whoever wants it saves the
  volume before, which is one of the steps, and 2.0.0 does not read what was
  saved. The caches fill again with the first jobs.
- No job that runs has to be cut: the controller of 1.x stops first and takes no
  other, and the steps wait for those that run before they remove anything. A job
  that 1.x took and did not begin leaves with its records. Its `uninstall` counts
  those before it deletes anything, and the steps say that each may have to be run
  again.
- **This is for the step from 1.x alone.** A later version moves the state of
  2.0.0 forward.

## What was considered

- **To bring only the history,** which no job in flight touches. Its rows speak
  of attempts and leases, so `status` would need the words of both models, for
  records that an archive keeps as well.
- **To take over the scale sets.** 2.0.0 names them in another way, so each one
  would be made again in any case.
- **A command of 2.0.0 that takes 1.x out.** It would be the `uninstall` of 1.x
  written a second time, with its store and its model, to run once on each
  machine. The first one exists and is tested.

## What is not verified

The steps come from the runbook and the code of 1.x, and nobody has run them from
the first to the last. They are rehearsed on a machine with 1.3.0 that has run a
job before 2.0.0 is published. Whether GitHub gives a job that 1.x took and did
not begin to the scale set of 2.0.0 is seen there too.
