# An image is tried by what a job does in it

- Date: 2026-12-28

## Status

Accepted.

## Context

[An image is followed by its reference](2026-12-28-an-image-is-followed-by-its-reference.md), and serves
once a runner was ready in it as one of its profiles. That its Docker answers does not say that a job can
use it: a setting, a variable or the kernel may keep it from making a network, from holding a container to
its limit or from building an image. The first job that needs it would be spent by that.

## Decision

- **A capsule that is only tried does what a job does with Docker before it is ready.** It makes an image,
  starts two containers on a network, of which one finds the other by its name and is held to a limit of
  memory, and builds an image.
- **The helper of the capsule does it,** as the user of the image, with the variables, the files and the
  client of Docker that a step of the job would have. The first thing that a job cannot do is why the
  capsule is not ready, in the words of Docker, as with all else that keeps it from being ready.
- **It has an empty cache,** since the variables and the files of a profile may name what is below `/cache`,
  and a try is of no repository that has one.
- **It builds in the Docker of the job,** also where a variable names another builder: that one has not the
  image of the try, and a step of the job may be what makes it.
- **Nothing is pulled.** The image of the try has the helper alone, so a registry that is away says nothing
  against an image or a profile.
- **What the kernel says of a limit counts,** and not that Docker took it: where Docker cannot give a
  container its limit, it starts it without one and only warns.
- **It has three minutes,** beside the three that any capsule has to be ready.
- **No job begins in a capsule that was tried,** since it would find there what the try left. The capsule
  gets no credential, and is removed with all that its Docker has.

## Consequences

- Each check of an image takes the room of a job for longer than its runner needs to be ready.
- What fails in a try is no more a fault of the image than any other failure of a capsule: the machine may
  be why. So the image is checked again, and is refused only for what it lacks.
- An image whose client of Docker cannot build, or a profile that breaks it, has no jobs, also when none of
  them would build.

## Alternatives considered

| Form | Why not |
| --- | --- |
| A program in the place of the runner, which ends with a code for each fault | It would need an order, codes and a file of its own, and what Docker said would stay in a log that is removed |
| To try it before each job | Each job would wait for it, and what it shows changes with the image, the profile and the engine alone |
| An image of a registry, such as one with a shell | A registry that is away or asks to wait would fail a good image |
