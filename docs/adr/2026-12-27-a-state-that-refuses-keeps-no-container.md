# A state that refuses keeps no container

- Date: 2026-12-27

## Status

Accepted.

## Context

The jobs may write on the disk that the state is on, and fill it. The state then takes no change, for
a minute or for days, while it may still be read. The jobs that run go on, and end. What each one
leaves on the machine is a part of what fills the disk.

The state says how a runner finished, and which part of the machine is taken. After a kill the next
controller goes on from it and from what the machine has.

## Decision

- **A runner that finished waits for no state that refuses.** It is removed from the machine and taken
  out of GitHub meanwhile. Before its end nothing changes: its credential leaves only once the state
  has that it is registered.
- **Its containers stay for a while, for the state to have how it finished,** since after a kill they
  alone would say it. After a refusal that is fifteen seconds. While the state gives no answer it is
  five minutes more: it may only be slow, when all the runners of a machine finish at once. When they
  go before the state has the end, the log has it.
- **Each step is kept in memory until the state takes it,** in the order in which it came about. When
  it had a job and when it finished are told with the step, since what is counted goes by them.
- **A stop asks the state once more for what it does not have,** since it may have been mended since
  the last try. That takes five seconds at the most, over all the runners. The log says what is left.
- **The part of the machine that a runner had is free when the state says that it is removed,** and
  not when its containers are gone. Two runners never have one place.
- **The count of a scale set takes a runner that finished for what it is,** though its row does not
  say so. By the row alone it might have the next job, and nobody would start for that one.
- **A controller leads a runner until its last step is written,** so no look for runners that nobody
  leads finds its row and leads it twice. What an engine makes of it once the machine was cleared is
  removed by that look.
- **A state that refused is left for five seconds, and each reason is logged once,** and ten of one
  trouble at the most. The log may be on the disk that is full.

## Consequences

- A controller that is killed while the state refuses loses how its runners finished meanwhile, and
  that a start failed. So does one that stops in order, when the state refuses the last try too. The
  next one finds a row with nothing on the machine, and closes it with no exit code.
- What waits in memory is held to the rows of the state: five steps at the most for each runner that
  it still shows, and none for one whose row it refused.
- A disk that hangs may hold a call, and with it the stop of the controller, for as long as it hangs.
  What finished is removed all the same.

## Alternatives considered

- **To write the end first and remove after it.** What the jobs left would stay on the disk whose room
  the state waits for.
- **One wait, whether the state refuses or gives no answer.** A short one loses how a runner finished
  when the state is slow, and a long one keeps what fills the disk.
- **To keep the capsule alone, which has the exit code.** What a job wrote inside it is a part of what
  fills the disk.
- **A second file for what the state refuses.** It would be on the same disk, and refused for the same
  reason.
