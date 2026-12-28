# A runner tells of its image in its own step

- Date: 2026-12-28

## Status

Accepted.

## Context

A new image comes into force while runners of the one before are at work. When starts fail in a row the
scale set waits longer for the next one, and when the image is why, it gives way to the one before. That
one stays until a job finished in the new one. What a runner says of all this comes with the steps of its
own life, and the state may refuse a write, or the controller be killed between two.

## Decision

- **A runner has one image from its row to its end:** the one that was in force when the row was asked for.
  Its container is made from that, whatever is in force by then.
- **Nobody begins with no image,** nor in an image or a scale set that is retired. A profile that has none
  asks for no room, since it would be kept for a runner that is refused, and begins within a minute of
  having one. When the state refuses a runner for what it is, that is of its scale set alone, which waits
  as after a start that failed, and the room is for the others.
- **What a runner says of its scale set and of its image is in the same change as its own step.** That it
  is ready ends the failures of both. That it finished counts a start that failed, or a job that finished.
  A step that is told again finds its row past it and says nothing more. So nothing is counted twice, and
  nothing is lost beside a step that was kept.
- **A start that went well is told again with the end,** when the state refused the step that said so.
- **A good start in any scale set ends the failures of its image,** and those of its own set alone.
- **An image answers only for what it lacks,** which the container of the job says by name: a program, a
  user, a folder, or a group that may use Docker. On any machine that is the same. All else that keeps a
  runner from being ready counts for the scale set, and not for the image: what the engine, the network or
  the gateway did, a time that was over, and a Docker or a runner that fails in the container. A slow
  machine, its kernel and a full disk do that to a good image, and what is heard does not tell which.
- **The image before stays until a job finished by itself in the new one,** with no error. A start, a probe
  or a job that was stopped is not enough.

## Consequences

- A machine that is out of order does not take a good image out of force, however many starts fail.
- An image in which Docker or the runner fails is not given up by itself. Its starts wait longer and
  longer, and the log says why. The probe that checks an image is what keeps such a one from coming into
  force, since no runner is ready in it.
- One more runner may begin in the image before when another comes into force as its row is written.

## Alternatives considered

- **Each failed start counts for the image.** An engine that is out of order for a minute would take the
  image of every profile out of force.
- **A Docker or a runner that fails in the container counts too.** It would give up an image in which they
  fall now and then. With a full disk it would give up a good one, and refuse the next one at its check.
- **A change of its own for what is said of the image.** A kill between the two would lose it, or count it
  twice when the next controller told it again.
- **The image of the profile when the container is made.** The state would name another one than the runner
  has, and an image could be removed under it.
