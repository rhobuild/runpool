# What needs a person is judged from the state

- Date: 2026-12-28

## Status

Accepted.

## Context

Runpool works alone for weeks. Whoever answers for the machine asks one question, whether something
needs him, and most often a program asks it for him each minute. An alarm for what a restart or a minute
repairs is one that he learns to pass over, and one thing that is told five times hides the other four.

The state has the answer in parts: the signs of life of the loops, whether the machine takes jobs, and a
code and a moment for what is wrong with a scale set, an address, an image or a gateway. But a controller
that ends leaves its last word there. The next one writes over it part by part, some of it after minutes.
A state that refuses changes stays as it was. The machine may sleep, and its clock may be set.

## Decision

### Where the answer comes from

- **One reading of the state, in one transaction, and whether a controller runs.** The judgment asks
  nothing more, neither Docker nor GitHub, and its clock is that of the reading. So whoever has the same
  reading has the same answer, and none is of half a change.
- **A controller runs while a program has the name of its instance,** which
  [each controller takes](2026-12-27-one-controller-of-an-instance-on-a-machine.md). It is read in the list
  of sockets of the kernel, `/proc/net/unix`. A list that cannot be read is an error, and never a controller
  that stopped.
- **The state says since when a controller is heard with no gap:** from its start, once it has the
  instance, or from the end of a silence of 4 minutes, as when the machine slept. A controller that is
  refused the instance writes nothing there.
- **What fails is in the row that it is about.** That of a scale set says also how its session goes, and why
  its runners take no job. [The sign of a loop](2026-12-28-each-loop-gives-a-sign-and-one-that-stands-still-ends-the-controller.md)
  says what fails and no row says, or one failure would be told by two names, or hide that of another address.
- **A code is told as whoever found it wrote it.** One that the judgment does not know is told at once, so
  a new one needs nothing here.

### What is told, and when

| What | When |
| --- | --- |
| The controller does not run | At once. Nothing is told then of its loops, its sessions, its runners, or whether the machine takes jobs |
| The state has no new sign of any loop, and a program has the name | 4 minutes after the last one, as one thing: five loops would hide that the state refuses changes |
| One loop has stopped, or never gave a sign | Once another one gave a sign 4 minutes after its last. Two signs of one that works may be 3 minutes and 45 seconds apart |
| A loop goes on and fails | After 11 minutes, since a row has the better name and is told after 10. Not for the disk or the engine while the machine takes no jobs for that, nor beside runners that stay on the machine |
| The machine takes no jobs for its disks or its networks | At once |
| It did not keep a job in when it was checked | At once, also while it takes no jobs for another cause. After 10 minutes when a controller before found it and this one has not checked it yet |
| It cannot be checked | After 10 minutes |
| Nobody has said yet whether it takes jobs | After 10 minutes, but not while its first check waits for an image or for the room that jobs have, nor beside a loop that keeps it back. Never for a stop |
| GitHub gives no answer or asks to wait, a registry gives no answer or no image, or nobody could say whether an image serves | After 10 minutes |
| Anything else with a code: a credential, a runner group, a scale set, a profile, an image | At once |
| No answer comes in the session of a scale set that serves, or something fails with each one, as a message that is not kept | After 10 minutes, with what fails. GitHub answers each minute, also with no job |
| Runners of a scale set do not start | After 3 in a row, and 4 minutes: several may begin at once, in one short trouble of the engine. Not while the engine is away, or the disks are low or not measured |
| Its runners start and take no job, as when GitHub gives them no credential | After 15 minutes, and while it goes on trying: the tries are up to 10 minutes apart |
| A runner has finished, or had its time, and is still on the machine | After 10 minutes, as one thing for all of them |
| A live job has no gateway, or one that takes no new networks | At once, and after 10 minutes |
| The only image of a name is still being pulled or checked | After 30 minutes |
| The runner of an image is at its end of life | From 7 days before, unless an image with a later one is on its way. At the end in any case |

- **Each thing is told once, for whom it is about.** A refused credential, and a GitHub that fails, are of
  the address with all its scale sets, a runner group is of itself, and a profile that can never run is of
  itself wherever it serves, with nothing said of its image, which nobody can check. Disks that are low, or
  that cannot be measured, are of the machine, and a registry that fails is of itself, each with the images
  that wait for it. Since when it is told is the moment of the first.
- **A machine that is not known to keep a job in is told by that alone,** with what was found or why it
  cannot be checked, since
  [no job begins there](2026-12-28-no-job-begins-before-its-machine-was-checked.md). What keeps the check
  from being made shows elsewhere too. So nothing is told meanwhile of runners that are not made or not
  removed, of an image that nobody could try, or of a loop that fails at either. While it cannot be
  checked, neither is that GitHub or a registry gives no answer: the check has to reach what a job does.
  What only a person ends is told beside it, as a refused credential.
- **An address that gives no answer has one name for as long as that lasts.** Its sessions and whoever keeps
  its scale sets find it at two moments, and it is told by the one that began first. A refused credential is
  told in place of both. Once GitHub answers again in a session it is over, though whoever keeps the scale
  sets looks some minutes later.
- **A rest that GitHub asks for is told of the address,** whichever call was given it. No runner of its credential
  starts meanwhile, so it is not told of its runners too.
- **A session that hears nothing, and with which nothing failed, is told only when its server answers in no
  other one.** Each change of the room of the machine ends the question of each set, so an idle set beside
  busy ones may get no answer for long.

### After a start or a sleep

- **What the rows say is told once each loop has given a sign since the controller is heard again,** or 4
  minutes after it. Until then they are of before.
- **What is judged by its age has its time again from there,** and so has what was found wrong with an image
  before. A stop of three days, or a night of sleep, makes nothing older.
- **That nobody knows yet whether the machine takes jobs has its time from the first of the starts that
  follow one another,** whether they end by a kill or in order. So a controller that ends again and again
  before the machine takes a job is told, and so is a check that failed when none of those after it gets
  to make it again. The start after a controller that lasted 10 minutes is the first again: that one may
  have waited for jobs to end.
- **What a controller before said of the machine is no answer of this one.** That it takes jobs, that it stops,
  or that its disks or its networks keep them away, says nothing until this one has judged it. That it did not
  keep a job in, or could not be checked, has its time again.
- **With no controller, an age is counted up to the last word in the state,** since nobody writes there
  that something has ended.

### Clocks

**An age is a distance, and counts in both directions.** After a clock was set back, a moment that is ahead
is as wrong as one that is far behind. A loop that works gives a new sign soon after. Since when a thing
goes on is then not known, and is left empty.

## Consequences

- A program that asks each minute may hear in the seconds of a restart that the controller does not run.
  That is true, and whoever wants to pass over it asks twice.
- Whoever asks has to be on the network of the machine. From another one each controller seems to have
  stopped, and the text says so.
- A program with the name may be the controller of a copy of the folder, or a command that takes the place
  of the controller. The state does not tell them from a disk that is full, so the text names the three.
- A controller that takes jobs, and ends every few minutes after that, is told only while it does not run.
  What restarts it is what knows how often.
- A clock that is set forward by more than 4 minutes, and a machine that wakes, make each sign old until the
  next one is written. Whoever asks in those seconds may hear that the state refuses changes.
- A clock that was set back passes the last sign of a loop that stands still. For some 8 minutes around it that
  loop seems to go on.
- An image that was wrong before a start is told 10 minutes after it, though nothing changed.
- The row of an image says why its last check failed until one passes. So an image that could not be checked
  while the engine was away may be told once the engine is back, by a name of its own: the next check may
  wait for its time, or for the room that jobs have.
- When GitHub asks to wait again after a rest is over, that is told anew 10 minutes later.
- When GitHub answers in the sessions again and fails in all else, the address is told anew some minutes later.
- Once the check has passed, GitHub is told 11 minutes later if it still fails, and a registry an hour
  later: so long may they be left before they are asked again.
- A machine that cannot be checked for another reason, while GitHub fails too, has that reason alone told.
  GitHub comes after it.
- After a restart on a machine that is full no job begins until some of its jobs end, and nobody is told.
- Runners that take no job are told while jobs wait for them. With none that waits nobody tries the next one,
  and what stopped the last may be over.
- The reasons are kept nowhere but in the rows, so nothing is told of what has ended.

## Alternatives considered

| Form | Why not |
| --- | --- |
| The controller writes its own alarms | One that has stopped, or whose state refuses, cannot write that. And each alarm would need somebody who takes it away |
| To tell a start by the moment in which the machine was closed | A controller that begins may find the cause that closed it still true, and keeps its moment. Before its first word the state has that of the one before it |
| Every cause for which the machine takes no jobs | The first one says what to mend. That a job is not kept in is the only one that cannot wait for it |
| To tell GitHub, and not the machine that cannot be checked | A job may go to it by a proxy, or by a network that its profile closes, and the check says which way did not work |
| To keep what a controller said last out of the state as it begins | The reasons would be lost with a kill, and each part of the controller would need to know which rows are its own |
| To try the name, or the lock of the folder, to see whether a controller runs | One that starts at that moment would be refused |
| To count the containers of controllers | It needs Docker, which may be what is out of order, and a container that runs says no instance |
| To tell that a controller stopped only after some minutes | A controller that is gone takes no jobs from its first second, and how long is too long is for whoever asks |
| A time for each code in the configuration | Many more fields, and few would know what to choose |
| The more exact name of two, once there is one | An address that gives no answer would change its name while it lasts, and each change reads as something new |
| To group nothing, and tell each row | One refused credential would be told for each of its scale sets |
