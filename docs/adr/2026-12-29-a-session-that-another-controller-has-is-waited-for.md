# A session that another controller has is waited for with no limit

- Date: 2026-12-29

## Status

Accepted. In version 2 it takes the place of
[The session wait has no deadline; what changes is what it reports](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-20-the-session-wait-has-no-deadline.md)
and of
[A crashed controller's broker session must be waited out](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-11-session-conflict.md).

## Context

GitHub gives a scale set one session, and refuses another one with a 409. A controller that was killed
closes none, and GitHub keeps its sessions until it has heard nothing in them for about a minute. The
next controller of the instance starts sooner than that.

[One controller of an instance works on a machine](2026-12-27-one-controller-of-an-instance-on-a-machine.md),
so there the other session is of a dead one. On another machine a controller that lives may have it, with a
copy of the state. The answer of GitHub does not say which of the two it is.

## Decision

- **The controller asks again every ten seconds, for as long as GitHub refuses.** It waits longer only when
  GitHub asks for that.
- **The wait is of one scale set.** The others serve, and the runners of this one are led to their end.
- **Each try is a sign of life,** so the wait is no
  [loop that stands still](2026-12-28-each-loop-gives-a-sign-and-one-that-stands-still-ends-the-controller.md),
  and the controller does not end for it.
- **After ten minutes a person is told,** by the code `session_down` and the words
  `another session has the scale set`. The log has them once, from the first refusal.

## Consequences

- After a kill a scale set hears of new jobs about a minute later. They wait at GitHub meanwhile.
- Of two live controllers of one instance, on two machines, each scale set is served by the one that has its
  session. The other asks until somebody stops one of them.

## Alternatives considered

| Form | Why not |
| --- | --- |
| To end the controller after a time | The next one finds the same session. Meanwhile nobody serves the other scale sets, nor leads the runners |
| To ask less each time, as for a scale set that is not there | What is refused is there, and is free again within about a minute after a kill. The set would find it minutes later |
| To give the scale set up | Its jobs wait for that one, and the session of a dead controller ends by itself |
