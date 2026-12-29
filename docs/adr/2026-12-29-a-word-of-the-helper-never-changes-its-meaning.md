# A word of the helper never changes its meaning, nor does an exit code

- Date: 2026-12-29

## Status

Accepted. In version 2 it takes the place of
[An adopted capsule is read in its own dictionary](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-27-an-adopted-capsule-is-read-in-its-own-dictionary.md).

## Context

The helper is [copied into the container of a job](2026-12-26-one-image-and-delivery-by-copy.md) before that
starts, and never after. A job may run
[for eight hours](2026-12-26-a-job-may-run-for-eight-hours.md), or for longer when its profile says so.
Another version of Runpool may come meanwhile, and its controller takes the job up. So a program reads what a
helper of another version says, and may be the older of the two when an operator goes back.

A word that is not known can be told from the others. One that is known, and means something else now, cannot.

## Decision

- **The words `ready`, `lacks`, `failed` and `busy` mean for ever what they mean in 2.0.0.** So do the codes 79,
  that no runner started in a capsule, and 80, that a gateway does not take the form of a policy.
- **Something new is a new word, a new field or a new code.** A word that is not known is told once in the log
  and ends nothing, and a field that is not known is passed over.
- **No runner ends with 79 for a reason of its own.** When its program does, the capsule ends with 1.
- **A capsule that a controller takes up is asked for `busy` alone,** since a job may be the one who writes the
  others by then. Its gateway, in which no job is, is heard in all that it says. An uninstall hears `ready` and
  `busy` of each capsule, to know whether it has a job.
- **The tests have each word and each code written out,** and not by its name in the code, so another one fails
  them.

## Consequences

- No controller has to ask a capsule for its version, and an update ends no job.
- What a program outside of Runpool makes of `exitCode` in `status --json` holds for each later release.
- A word that was badly chosen stays for as long as a helper that says it may live.
- The form of a policy is another matter, and has a number of its own:
  [a live job follows the networks of its machine](2026-12-28-a-live-job-follows-the-networks-of-its-machine.md)
  says what a second one asks for.

## Alternatives considered

| Form | Why not |
| --- | --- |
| A version of the words, that a controller asks for first | A capsule that has ended answers nothing, and one of another version would have to be ended or left unread |
| To end the capsules of the version before | Each update would end the jobs that run |
| To copy the new helper into the capsules that run | The one that runs is the first process of its container, which ends with it |
