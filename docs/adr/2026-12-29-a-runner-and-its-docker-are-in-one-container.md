# A runner and its Docker are in one container

- Date: 2026-12-29

## Status

Accepted. In version 2 it takes the place of
[Runner and dockerd share one network namespace](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-11-shared-network-namespace.md).

## Context

A workflow is written for a machine where the runner and Docker are side by side. A step opens at `localhost`
the port that a service publishes. It mounts a folder of its own into a container, by the path that the step
sees. `container:` and `services:` of a workflow count on both.

What a job starts by its Docker has to stay within the limits of the job, and within what
[its gateway](2026-12-25-a-job-has-a-closed-network-and-a-gateway-that-routes.md) lets through.

## Decision

- **The container of a job holds the helper, the Docker of the job and the runner.** All three have its
  network, its files and its limits.
- **The containers of the job are made by that Docker, inside.** Their networks are inside too, so what they
  send leaves by the container of the job, and then by its gateway.
- **Docker listens where every tool looks for it,** at `/var/run/docker.sock`, and the runner starts once it
  answers. Runpool gives it no option.
- **What Docker keeps is in a volume that goes with the container.** An image that one job pulled is not there
  for the next.
- **Both come from the image of the job,** so an image of an operator has both.

## Consequences

- A port that a container of the job publishes is taken for the steps too, as on any machine.
- The runner, its Docker and all that the job starts share the processors, the memory and the processes of the
  profile, less the part of the gateway.
- The container has to be privileged, or no Docker would run in it.
- When that Docker ends before the job, the log says so and the runner goes on. No other job notices.

## Alternatives considered

| Form | Why not |
| --- | --- |
| Docker in a second container, on the network of the first | The ports would do, and the folders of a step would not be there: each one would have to be in a volume of both. The limits of the profile would be split between the two |
| Docker in a second container with a network of its own | A published port would not be at `localhost` |
| The Docker of the machine, by its socket | Its containers would be outside the network, the limits and the life of the job, and whoever has that socket is root on the machine |
