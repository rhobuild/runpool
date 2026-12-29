# Each loop gives a sign, and one that stands still ends the controller

- Date: 2026-12-28

## Status

Accepted.

## Context

The controller works in loops: one hears each scale set, one keeps the sets, one counts the runners, and
others look at the disk, the networks and the images. A loop may stop for good: two parts wait for each
other, a call goes on after its limit, or a line of the log is never taken. The process goes on, and the
machine takes no jobs or looks after none.

Docker starts a container again when its process ends. It does nothing for one whose health check fails.

Other programs know of the loops by the state alone, which keeps for each when it last passed and what
failed in it. The state may refuse a change, or hang with its disk. It has rows for the scale sets, the
addresses and the images too, and each says what is wrong with it. Whoever watches a machine wants one
name for one thing, as [what needs a person](2026-12-28-what-needs-a-person-is-judged-from-the-state.md) says.

## Decision

### The sign of life

- **Whoever works for a loop says so once a pass has ended, and what failed in it that no row says.** A
  pass that failed is a pass: whoever works has not stopped. Nothing is said before some work is done.
- **What is in a row is not in the sign:** what fails in a session, which the row of its scale set has, an
  address that refuses or gives no answer, and what is wrong with an image. The sign has the rest: the
  state that refuses, the engine, the disks, the networks, and a registry that says of no digest that a new
  image has it, for which there is no row yet. So what fails is told once, and a loop that fails by itself
  is seen beside it.
- **The sign of a loop is that of the one who is furthest behind.** That of the sessions is of every
  listener and of the keeper of the sets, so it comes also with no set at all. That of the count is of the
  count and of the look for runners that nobody leads.
- **It says who fails and with what, and since when somebody of the loop has.** The state keeps the
  beginning of a long text, so when several fail all their names come before the first reason.
- **One who has just begun counts from there,** so he who never ends his first pass is not hidden. One who
  works no more, as the listener of a set that was retired, counts no longer.
- **A pass that may last for minutes says that it goes on,** with what is known to fail by then: the keeper
  of the sets after each answer of GitHub and each set that it changes in the state, the count after each
  set too, and the look for runners after each one that it removes. Hundreds of changes take seconds, but a
  state that gives no answer holds each of them for five. A listener says it each minute while GitHub asks
  him to wait. A pull of an image goes on beside its loop.
- **One goroutine writes the signs, and no loop waits for it.** A loop only leaves its word in memory.
- **A loop has stopped when another one gave a sign four minutes after its last.** With no new sign of any,
  all of them have: the state takes nothing, or no controller runs. A loop is not judged by its age alone,
  since the signs of a state that refuses grow old one after the other.
- **A sign that comes after four minutes with none begins the word of the controller anew.** What the state
  says of before may have ended meanwhile, as while the machine slept.
- **A sign has the moment of the pass,** and not that of the writing. So a state that took nothing for an
  hour does not show as alive who has hung since then. The moment is by the time of day as it is at the
  writing, by which its reader goes.
- **A sign is written again once it is a minute old, and at once when it says something else.** The passes
  of a listener may be three minutes and three quarters apart, and no sign that is there is older than four
  minutes while its loop passes and the state takes it.

### The end

- **The controller ends with an error when something has stood still in it for ten minutes:**
  - somebody has ended no pass, and the error names him and what his last sign says that fails;
  - a call to the state has not ended, or a line of the log, whoever made it;
  - its start has not come to where the loops run, from the moment when the state is open.

  Docker starts it again, and the jobs go on meanwhile.
- **The process ends at once with that error.** It waits neither for the loops, nor for the state to close,
  nor for a line of the log, since each of them may wait for what hangs.
- **The ten minutes are counted from the work, in the process, and not from what the state has.**
- **They are counted in steps of ten seconds that the watch itself has waited for,** and not as a time
  between two moments. A machine that sleeps, or a container that is paused, makes no step, and the first
  one after it is one more. So whoever slept with the machine is not taken for one who hangs, and no clock
  that somebody sets is asked.
- **The watch neither writes nor logs,** or it would hang with whom it watches.
- **Each call to the state and each line of the log is watched in the one place through which all of them
  go.** They are what every part waits for and what no limit surely ends. Some who make them have no
  passes: who leads a runner may wait for hours for the end of its job, and the admission of jobs for news.
  And who only waits behind a call that hangs ends in time, with an error that says no more than that the
  state is slow.

## Consequences

What ends the controller is what a new process does not have: a lock that nobody lets go, a call that
never comes back, a log that takes no line.

What does not end it:

- a state that refuses, as on a full disk, that is slow, or that gives no answer in the time of a call.
  Each call ends, and so does each pass, which says so. The signs in the state grow old, so the health
  check fails, and the log says why once;
- a GitHub or an engine that refuses, gives no answer or asks to wait, since each call has a limit. An
  engine that has given no answer for ten minutes ends the controller by a rule of its own;
- a long pull, many addresses, and a machine that sleeps.

A disk that hangs, and does not refuse, holds the call that waits for it, whatever its limit. After ten
minutes the controller ends, whoever made that call, and the next one waits for the disk as it opens the
state, which has the time that it needs. So it ends once, and not again and again. Until the disk answers
the jobs go on with nobody who looks after them, as after any end of the controller.

The first pass after a start may take ten minutes, as any other.

What is asked about one address is one part of a pass. When the address has many hundreds of runner groups,
and GitHub takes nearly half a minute for each page of them, the sign of the sessions gets older than four
minutes meanwhile, and nothing ends.

A part that is new calls the state and writes its lines as the others do, and is watched in both with
nothing more. What else it may wait for has a limit, or it says when it goes on.

## Alternatives considered

- **To leave it to the health check.** No plain Docker starts an unhealthy container again.
- **To count from the signs in the state.** A full disk would then end the controller every ten minutes,
  and no new one mends a disk.
- **To watch only those who have passes.** Whoever has none could hold the state or the log for good, and
  each loop would still end its passes, with an error that nobody can tell from that of a slow disk.
- **To go on while the disk of the state hangs.** Whoever was in a call then may never come back, even once
  the disk answers, and only a new process has another in his place.
- **To have the sign say all that fails in its loop.** The rows say most of it too, and only the text would
  tell which of the two is about the same thing.
- **To have each loop write its own sign.** Each would wait for the disk, and the sign of the sessions
  needs all the listeners at once.
- **To measure the time since the last pass.** Whether the clock of a process goes on while its machine
  sleeps differs from one system to another. Where it does, each loop would seem to hang as the machine
  wakes.
- **To start again only the loop that hangs.** What it holds, as a lock or the connection to the state,
  stays with the goroutine that nobody can end.
