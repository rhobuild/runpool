# A job may run for eight hours

- Date: 2026-12-26

## Status

Accepted.

## Context

GitHub has two limits for a job on a machine of one's own, which is where every job of Runpool runs:

- **The `timeout-minutes` of the job.** It is
  [360 when the workflow says nothing](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#jobsjob_idtimeout-minutes),
  and a workflow may say more.
- **[Five days](https://docs.github.com/en/actions/reference/limits),** whatever the workflow says.
  The limit of six hours on that page is of the machines of GitHub.

The message by which GitHub gives a job does not say its `timeout-minutes`, so Runpool cannot follow
that value.

A runner that hangs says to nobody that it ended, and neither does a container that can no longer
answer. With no limit of Runpool, one of them would keep its place, and a container with every right
on the machine, until a person came.

## Decision

- **Runpool ends a job after eight hours when its profile says nothing else.** Another time is
  `jobTimeout`, of a tier in version 1 and of a profile in version 2.
- **The limit is of the profile,** because the shape of the work is declared there. One for the
  whole instance would give the longest work the patience of the shortest.
- **A longer job asks twice:** by `timeout-minutes` in its workflow, and by `jobTimeout` in its
  profile. The lower of the two ends it.
- **The limit of Runpool stands above the one that GitHub gives by itself.** GitHub ends a healthy
  job that takes too long: it cancels the job, the runner ends, and Runpool sees that end. All of it
  needs time after the 360 minutes, and eight hours leave two for it.
- **A restart of the controller gives a job no new time.** A container that hangs would otherwise
  have the whole limit again after each one.
- **An end by this limit is told as such,** so nobody takes it for a job that failed or for one that
  GitHub cancelled. In version 1 the controller that started the container says it, and one that
  found it after a restart says only that its wait failed.

## Consequences

- With the eight hours, a workflow that says nothing of its time never meets the limit of Runpool
  while its runner answers.
- A job whose workflow lets it go on for more than eight hours is ended by Runpool all the same,
  until its profile gives it the time.
- GitHub also has a `timeout-minutes` for each step, of
  [360 at most](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#jobsjob_idstepstimeout-minutes).
  It does not say what becomes of a step that sets none in a longer job, and no run has shown it.
- A runner that hangs keeps its place for eight hours. A profile whose work is short may say less,
  and has the place back sooner.

## Alternatives considered

| Limit | Why not |
| --- | --- |
| The one of each job | GitHub does not say it |
| None | What hangs would keep its place, and its rights on the machine, until a person came |
| Six hours | It is the same as the 360 minutes of GitHub, and which of the two ended a job would be chance |
| Five days, the longest that GitHub allows | What hangs would keep its place for five days, and few jobs need as much |
