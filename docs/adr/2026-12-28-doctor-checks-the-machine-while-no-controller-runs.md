# Doctor checks the machine while no controller runs

- Date: 2026-12-28

## Status

Accepted.

## Context

`runpool doctor` says what would keep a controller from serving, before one does. A controller begins no job
before [the check of its machine](2026-12-28-a-machine-is-checked-as-soon-as-an-image-is-in-force.md), which
starts containers and takes minutes and the room of a job. A person may ask at any moment, also while a
controller gives that room to jobs, and may end the command in the middle. What the check makes needs an
owner on the machine by which it is found again, and on a machine that is new there is no instance yet.

The check stands in the place of one job, and says nothing of a way that this job does not go. So a check of
doctor is worth what a controller would find only when both choose the same job.

## Decision

- **Beside a controller doctor makes no check.** It tells the last one from the state, with its date, and
  why that controller takes no jobs or gives no sign of life, by
  [the one judgment of the state](2026-12-28-what-needs-a-person-is-judged-from-the-state.md).
- **The last check is a yes or a no only when the state shows that this controller made it:** it takes jobs,
  or the check is not older than its first word. Else it may be of the controller before, and doctor says
  that the machine was not looked at. So it does when the state has no new sign of any loop.
- **With none it makes the check, by the code of the controller,** and only once it knows that none runs: from
  [the name of the instance](2026-12-27-one-controller-of-an-instance-on-a-machine.md) on the network of the
  machine, asked again just before it begins.
- **It checks in the place of the job that the next controller would choose,** by the same code: among the
  profiles that have an image in force in the state, and by that image. Runpool pulls by the digest, so the
  engine does not know such an image by its tag.
- **While no profile has one, as on a new machine, it goes by the image that each profile names,** as the
  machine has it. When that is not there it says so, since a proxy that the image may name is not known.
- **It never stands for a profile whose jobs cannot begin:** one with a file that cannot be used, or that is
  too large for the machine. Both see that with no try, so it holds from the start of a controller on. When
  no profile is left the machine is not checked.
- **Its check has an instance of its own, `doctor`,** which no controller can have, since theirs are of eight
  hexadecimal digits. Whoever makes it has that name on the machine as a controller has its own, so
  two of them never remove what the other tries with.
- **What is of that instance is removed before the check and after it,** also when a person stops the command.
  The engine may still make what a check that was cut had asked for, so that is looked for once more some
  seconds later.
- **Each start of a controller removes it too.** While a doctor that goes on has the name, the controller
  tries again each minute, since that one may be killed yet. No job waits for it.

## Consequences

- A controller that starts while doctor checks makes its own check beside that one. Both take the room of a
  small job for some minutes, and neither touches what the other made.
- Jobs that go on after their controller was stopped share the machine with the check of doctor, which asks
  nobody for its room.
- Doctor asks no registry. Where no image is in force yet, the first one that a controller gets may be of
  another profile, or have another proxy, and its check then stands for another job.
- What a doctor that was killed left stays until the next doctor or the next start of a controller. Until then
  it takes a network and some memory, and nothing of it runs a job.

## Alternatives considered

| Form | Why not |
| --- | --- |
| A check beside the controller that runs | It takes room that the controller has given or will give to a job, and says nothing that its own check did not |
| One that the controller makes when doctor asks | The controller would need a way to be asked, which nothing else needs, and its walls do not change while it runs |
| To take the image of each profile by the name in its configuration alone | A tag may have moved since, and what was pulled by its digest has none, so the check would seldom be that of the next controller |
| To make the check with the instance of the folder | A new folder has none, and a controller that starts there would find containers that its state does not know |
| A new instance for each check | Nobody could find what a killed one left without removing also what another one tries with |
