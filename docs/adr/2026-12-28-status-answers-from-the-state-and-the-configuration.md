# Status answers from the state and the configuration

- Date: 2026-12-28

## Status

Accepted.

## Context

Two programs ask about a controller again and again. Whatever starts it again when it does not live asks
whether to do so. Whatever calls a person asks whether something needs him. They ask most when something
is out of order, and that may be the container engine, GitHub, the disk or the controller itself.

[What needs a person is judged from the state](2026-12-28-what-needs-a-person-is-judged-from-the-state.md),
which has what the controller found. It does not have what was written in the configuration since that
controller began.

## Decision

- **`runpool status` reads the state and the configuration as they are now, and asks nobody else,** neither
  the container engine nor GitHub nor the controller. It opens the state to read alone.
- **`--alive` goes by [the signs of life of the loops](2026-12-28-each-loop-gives-a-sign-and-one-that-stands-still-ends-the-controller.md)
  and by nothing else,** since a new start mends nothing else. It does not read the configuration, so one that
  is wrong ends no controller that serves with the one of before.
- **`--check` tells what the state shows, and what the next start would find in the configuration:** that it is
  refused, or that a profile would get no job, because a file of it is wrong or because it asks for more than
  this machine has. Both have the code that the controller gives to such a profile, and say that a controller
  that runs goes on by what it read before. One that the controller has found already is told once, in its words.
- **What cannot be read ends with 1 and its reason, and is never an answer.** Only a folder with no state, and
  with nothing that one left, is that of a controller that never began. `--check` tells that as a controller
  that does not run.
- **So does a damaged state, wherever the damage is.** SQLite reads one that has lost a part of an index with
  fewer rows and no error, and no controller starts with it. So `--check` has SQLite judge the whole file
  first, as a start does. `--alive` does not, since no new start mends that.
- **Each has an end:** 5 seconds for `--alive`. For `--check` it is 30, with 5 of them at most for what it reads
  in the state once that is judged. A disk that hangs, and does not refuse, has 5 more.

## Consequences

- Both answer while the engine and GitHub do not. What only those know is told as old as the state has it.
- `--alive` still ends with 0 in the 4 minutes after a controller has ended. It is for whoever has the
  container of the controller, and sees that end by itself. After the first start, and after one that
  follows some minutes with no controller, it ends with 1 until each loop has passed once. So a health
  check needs a start period.
- A profile that was corrected in the configuration is told until the controller starts again, since the one
  that runs still gives it no job.
- `--check` reads the whole state each time that it is asked. One with 90,000 jobs is a file of 29 MB, and is
  judged in 0.2 seconds while the system has it in memory.
- The state says the same after both, and SQLite may leave beside it the two files by which it reads one.
  They are there while a controller runs. Without them neither answers in a folder that may not be written,
  and each says why.
- `--check` prints nothing when nothing needs a person, so a timer that sends what a command prints sends
  nothing then.

## Alternatives considered

| Form | Why not |
| --- | --- |
| `--alive` that fails for whatever needs a person | A refused credential would start the controller again for ever |
| To ask the controller itself | One that stands still does not answer, and it would need a way to be asked, which nothing else needs |
| To ask the container engine whether the controller runs | It may be what is out of order, and a container that runs says nothing of the loops in it |
| To judge the configuration in `doctor` alone | Nobody calls that each minute, and a file that is refused shows only at the next start, which may be that of a night |
| Damage that nothing meets, left to `doctor` and to the next start | An answer that lacks what the state has lost reads as one of a machine that is well |
| The configuration that the controller began with, kept in the state | A secret that somebody wrote in a wrong place of it would be in the state too |
