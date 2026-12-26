# A raise of the capacity delivers what waited

**Status:** implemented
**Date:** 2026-12-24
**Amends:** [advertised capacity](2026-08-11-advertised-capacity.md) — that a job which queued while the capacity was zero is never delivered

## Context

The first record measured that a job which queues while a session announces
zero stays excluded for good: twelve minutes of free capacity and two new
sessions did not bring it, and only a new run did. The live contract held that
answer.

GitHub gives another one since the week of 2026-11-23. In five weekly runs, the
job that had queued under zero arrived with the first poll that announced one.
GitHub documents neither answer.

What did not change is zero itself: the session is given no job and no
statistics, so it still cannot learn that work waits for it.

## Decision

- The live contract holds two answers, each with a test of its own: nothing is
  delivered at zero, and a raise delivers what waited.
- Closing admission by announcing zero delays a job and does not lose it.
  Nobody has to queue it again, unless admission stays closed for the 24 hours
  after which GitHub cancels a job in its queue.
- The announced capacity is still the total that a binding may hold, and the
  [discovery credit](2026-08-13-admission-credits.md) still rotates, because a
  binding at zero is as blind as before.

## Consequences

- If GitHub goes back to its first answer, the second test fails and the first
  does not. A job that queued while admission was closed then needs a new run,
  and the runbook has to say so.
- The statistics that a session receives at zero are written to the log of the
  contract and judged by no test. If they begin to arrive, the discovery credit
  is no longer needed, and nothing breaks meanwhile.
