# A cache volume is of one repository

- Date: 2026-12-29

## Status

Accepted. In version 2 it takes the place of
[Persistent cache binds to repository-scoped scale sets only](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-11-repository-cache-scope.md).

## Context

A volume that stays between the jobs of a repository saves them much time, and has what each one left there. It is
mounted as the container of the runner is made, and GitHub gives the job afterwards.

The scale set of an organization gets the jobs of all its repositories, and GitHub gives any of them to any idle
runner. The weekly contract measures it, in `test/contract/githubactions/assignment_test.go`: of two runners that
were each made for the job of one repository, each one ran the job of the other. What asks for a runner has no
field that says for which job it is.

## Decision

- **Only an entry of repositories may have `cacheVolume: true`.** With an organization or an enterprise in it the
  configuration is refused.
- **What binds a volume to a repository is the scale set of the runner,** and never what a message of GitHub says of
  a job.
- **None is of an entry that accepts public repositories,** where the job of a stranger could leave files for the
  next one.

## Consequences

- A repository of an organization that needs the volume has an entry of its own.
- The jobs of an organization keep files by `actions/cache`, which GitHub has.
- In the same measure the message that a job had completed did not come in the six minutes that were watched, so a
  runner is over when its container ends, whether GitHub says it or not.

## Alternatives considered

| Form | Why not |
| --- | --- |
| To mount the volume of the repository whose job is waiting | Another job may come to that runner, and would read and change it |
| To mount it once the runner has its job | A job may start as soon as the runner has it, and a volume enters no container that runs |
| One volume for a whole organization | Each repository would read and change what the others left |
