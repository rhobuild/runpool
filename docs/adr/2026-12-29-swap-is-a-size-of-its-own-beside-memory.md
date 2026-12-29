# Swap is a size of its own, beside memory

- Date: 2026-12-29

## Status

Accepted. In version 2 it takes the place of what
[Scheduling uses explicit parallelism and provider-neutral resource units](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-14-scheduling-and-swap.md)
says of swap.

## Context

Docker takes the memory of a container and its swap as one number, the sum of both. When it is given the
memory alone it lets the container have
[as much swap as memory](https://docs.docker.com/engine/containers/resource_constraints/#--memory-swap-details).
So a file that says nothing of swap would give some, and nobody would have counted it.

Swap is slower than memory by far, on a disk that the jobs share, and what a job has in memory may be written
there.

## Decision

- **`swap` of a profile is what a job may have beside its `memory`.** Without the field it is `0B`, which is
  none. There is no word for swap with no limit.
- **The adapter of Docker alone knows the sum,** and always gives it, also when the swap is none.
- **The swap of the machine is a part of its room, as its processors and its memory are.** `reserve.swap` is
  what jobs never get. The jobs that run at once fit in the rest, and a profile that asks for more than all of
  it takes no job. One that asks for none is not held back by it.
- **Swap that could not be read is not none.** A profile that asks for some takes no job then, and no profile
  does while `reserve.swap` asks for some.
- **The gateway of a job has none.** The job has all that its profile says.

## Consequences

- Another `memory` in a profile changes nothing of its swap.
- The kernel ends a process of a job that takes more than its memory, and than its swap when it has some.
- On a kernel that cannot limit swap no job starts, also with none in the file: Docker says so as it makes the
  container, which is then refused.
- What a job has in memory may stay on the disk of a machine with swap, so
  [the threat model](../threat-model.md#what-you-have-to-do) asks to encrypt it.

## Alternatives considered

| Form | Why not |
| --- | --- |
| One number for both, as Docker has it | Whoever raises the memory and forgets the other number takes swap away |
| To leave it to Docker | Each job could have as much swap as memory, and all of them together more than there is |
| No swap for any job | A job that needs more memory for a moment would need a larger profile, for which the machine may have no room |
