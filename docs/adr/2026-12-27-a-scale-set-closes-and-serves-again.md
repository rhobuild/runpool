# A scale set closes and serves again

- Date: 2026-12-27

## Status

Accepted.

## Context

A scale set stops taking jobs for many reasons: its profile left the configuration, its labels
changed, GitHub refused it, or its profile has no image yet. Some of them pass, and the set is
wanted again with the same row. As a controller starts, the sets have runners of the controller
before it, and nobody knows yet which sets are wanted, nor by which credential GitHub is asked.

## Decision

- **A set is open or closed, and either may follow the other at any time.** A closed one has no room
  for a job and starts no runner. A set that nobody wants any more is closed in the same way.
- **A closed set leads its runners to their end.** One that has no job yet waits for it as in an
  open set, and after two minutes at the latest GitHub is asked to let it go. While GitHub cannot be
  asked the runner stays, until its time is over. GitHub may have given the set a job that has not
  reached that runner, and without it the job would go back.
- **What serves again goes on from where it was:** the number of its jobs, its failures and the
  pause after them. A set whose runners do not start would else start one each time it is served.
- **A closed set is over when neither the machine nor GitHub has a runner of it, and the state says
  so.** Whoever waits for that deletes the set at GitHub and retires its row. What leads the runners
  does neither.
- **Who asks GitHub is looked up before each question, with the pause of the same credential.**
  While the credential of a set is not known GitHub is asked nothing about it, which is no failure.
- **A profile that left the configuration has no size.** Its set starts nobody, and the runners that
  it has hold the size of their rows. A job of it that is alive ends its work with no private
  network, since nobody allows it one any more.

## Consequences

- A controller has each set that is not retired before it leads a runner, closed until it is known
  to be wanted. It has it until the controller ends, also once it is over.
- A job that GitHub gave to a set with no runner for it goes back once the set closes, after some
  five minutes, unless the set serves again before. The set may be over sooner than that.
- A set whose credential is known no more is over once the state says that GitHub has none of its
  runners. GitHub takes one away by itself when it has not connected for some days.

## Alternatives considered

- **A set that closes for good, and another one in its place when it is wanted again.** The other
  one would know nothing of the failures of the first, and would start at once.
- **To end at once whoever waits for a job.** The job may be on its way, and GitHub is taken to end
  one that goes back three times.
- **To tell the credential of a set each time that it changes.** Where that is forgotten once, a set
  goes on asking while GitHub asks its credential to wait.
