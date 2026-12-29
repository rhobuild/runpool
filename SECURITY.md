# Security policy

## Reporting a vulnerability

Report privately through GitHub's security advisory form on this
repository ("Report a vulnerability" under Security). Please do not open
a public issue for a suspected vulnerability.

Include what you did, what happened, and what you expected. A proof of
concept helps; a full exploit is not required.

You can expect an acknowledgement within a week and an assessment within
two. A release corrects a confirmed fault within 72 hours when a job or
the network can reach it, and within 7 days when only the operator can.
For a fault of Runpool that time runs from the day that we confirm it, and
for one of a library from the day that a correction of it exists. Runpool
is maintained by a small team, so those are honest targets rather than a
contractual response time. If a report is confirmed, we will agree a
disclosure timeline with you and credit you unless you prefer otherwise.

## Supported versions

Every fix lands on `main`, and reaches an installation through a release.
The most recent release is the one that receives them; a fix is not
backported to an earlier version.

A fix is public before it can be installed. GitHub runs no check in the
private copy of an advisory, so the fix is proved on `main`, and the
release follows on the same day.

## What is in scope

Anything that breaks what [the threat model](docs/threat-model.md) says
holds, by a fault of Runpool or by a job that does not use its strength as
root. That page is of version 2, and a release of 1.x has
[its own](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/security/threat-model.md).
The most valuable reports concern:

- a job that reaches another job, the machine or a network that is closed
  to it;
- a secret of the controller in a job, in the log, in the state or in an
  error;
- the removal of something that is not Runpool's;
- jobs that together get more processors or memory than the reserve leaves
  them.

## What is out of scope

What the threat model says that nothing stops:

- **A job that uses its strength as root.** Its container is privileged, so
  it needs no fault in the kernel, in Docker or in Runpool to act on the
  machine, and from there on the controller and its credentials. Run only
  workflows that you would trust with root on that machine, and give Runpool
  a machine of its own.
- **Whoever may use Docker's socket on the machine,** which makes him root
  there. The controller has it too, so whoever controls it controls the
  machine.
- **A job that fills the disk,** which jobs share with no limit for each.
- **A job that reads the credential of its own runner,** which serves for
  that runner alone.
- **The workflows of strangers in a public repository,** such as those of a
  pull request from a fork. GitHub advises against runners of your own there.

Runpool is a resource and hygiene boundary for CI you already trust. If
a report's premise is that it should contain hostile workflow code, the
answer is in the threat model rather than in a patch.
