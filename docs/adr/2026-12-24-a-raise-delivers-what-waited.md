# A raise of the capacity delivers what waited

- Date: 2026-12-24

## Status

Accepted. In version 2 it takes the place of
[Advertised capacity is a total, and zero is forever](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-11-advertised-capacity.md).

## Context

With each poll a session announces a number for its scale set, the capacity. What GitHub does with
it rules how Runpool shares a machine among its sets, and how it stops taking jobs:

- **The number is a total.** It counts the jobs that the set already has, and is not how many more
  it could take.
- **GitHub fills it again as soon as a job ends.** The next job may come before the machine has
  cleaned up after the last one.
- **At zero a session hears nothing.** It is given no job and no statistics, so it cannot learn that
  work waits for it.
- **A raise delivers what waited.** A job that queued under zero arrives with the first poll that
  announces one. It did so in five weekly runs, since the week of 2026-11-23. Before that week it
  stayed excluded for good, and only a new run brought it.

GitHub documents neither answer to a raise. `internal/githubactions/simulator/marks.go` says what
each behaviour rests on.

## Decision

- **A set that may be given a job announces a total:** the jobs that it has, and those that it may
  still be given. It is never the free room alone.
- **In version 2 a set that is offered no place announces zero, also while its jobs run.** With the
  number of those jobs GitHub would give it the place of each one that ends, and no other set would
  have a turn. One that is offered a place announces one more than it runs, and while no work is
  known to wait each set announces all that would fit.
- **To close admission is to announce zero.** It delays a job and does not lose it. Nobody has to
  queue it again, unless admission stays closed for the 24 hours after which GitHub cancels a job in
  its queue.
- **Sight goes round,** because a set at zero is blind. Version 2 offers the free places in turn,
  and the sets with no known work are asked together. Version 1 rotates its
  [discovery credit](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-13-admission-credits.md).
- **The live contract holds two answers, each with a test of its own.**
  `TestNothingIsDeliveredAtZeroCapacity` holds that nothing is delivered at zero, and
  `TestAWaitingJobIsDeliveredAfterARaise` that a raise delivers what waited.

## Consequences

- If GitHub goes back to its first answer, the second test fails and the first does not. A job that
  queued while admission was closed then needs a new run, and the runbook has to say so. The way out
  of version 2 is that a set which is offered no place announces one, and then GitHub ends some jobs
  of a machine that stays full.
- The statistics that a session receives at zero are written to the log of the contract and judged
  by no test. If they begin to arrive, no set has to be asked in turn to learn of its work, and
  nothing breaks meanwhile.

## Alternatives considered

- **To announce the free room.** GitHub counts the jobs that run in the number, so a set with as
  many jobs as free places would be given none.
- **To announce at least one for every set.** Each would see its work, and together they would be
  given more jobs than the machine has room for. GitHub takes back a job that no runner took after
  five minutes.
