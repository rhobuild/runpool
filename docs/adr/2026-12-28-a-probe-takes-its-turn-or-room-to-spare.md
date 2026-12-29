# A probe takes its turn as a job does, or only room to spare

- Date: 2026-12-28

## Status

Accepted.

## Context

Some things are known of a machine only once a runner was made on it: that an image has what a runner
needs, or that a job reaches no other. Such a runner is of no scale set. It takes room beside the jobs,
which may fill the machine for days, and the first job may have to wait for what it shows. Another one
only shows more than a smaller one did, and no job is to wait for it.

## Decision

- **A probe waits for room as a job that is here,** in the one turn that all the scale sets have. Whoever
  was served goes last, and room is kept for one that does not fit yet. So no line of jobs goes before
  a probe for ever. Probes begin in the order in which they were asked for.
- **One that no job is to wait for takes only room to spare:** what is free just then beside all that waits
  for its turn. With none it ends at once and says so, so no room is kept for it. Whoever asked does without,
  or asks again later.
- **It runs while no job may start.** What lets jobs start may wait for it. It holds no room beside a
  runner that nobody can remove, as a scale set does not.
- **GitHub is asked nothing about it,** and it gets no credential.
- **It has a row like any runner,** with the purpose of a probe, its image and no scale set. By that row
  its place is taken, and the next controller removes what one that was killed left of it.
- **It has a time of its own, from when it begins.** The wait for room is of whoever asked, and may be
  long. With one limit for both, a probe that hangs would hold the room for as long as it might have
  waited.
- **Its answer waits for nothing but itself.** What the machine has of it is removed after that, as of any
  runner, and its room is free once the state says so.
- **What it shows is for whoever asked.** Its row counts nothing for its image, which the one who asked
  passes or fails.

## Consequences

- On a machine that is full a probe waits until enough jobs end, since none is stopped for it. While it
  waits no room is offered to the jobs that GitHub still holds, so whoever asks for probes asks for few.
- One that takes only room to spare may find none for days on a machine that is always full.
- A stop cuts a probe that runs, and it says that it was cut and not that something is wrong. It starts
  again from nothing with the next controller.
- A probe that could never run is refused when it is asked for, as one whose size does not fit on the
  machine or takes no place there. It would have room kept for as long as somebody waits.

## Alternatives considered

- **Room kept for probes alone.** It would stand empty nearly always, and on a small machine there is
  none to spare.
- **A probe that waits for room to spare.** It would hold up whoever asked for as long as the machine is
  full, and no other room would be tried meanwhile.
- **A probe before all the jobs.** A few images that fail and are tried again would hold the jobs.
- **A probe as a runner of the first scale set that has the profile.** It would count among those of the
  set, and there may be no set yet, or one that is closed.
