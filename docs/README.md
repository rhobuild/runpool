# Runpool documentation

These pages are of version 2, which is not released yet. Those of 1.x are
[at the tag of 1.3.0](https://github.com/rhobuild/runpool/tree/v1.3.0/docs).

## Run Runpool

- [Threat model](threat-model.md): what is protected, from whom, and what nothing stops. Read
  it before you choose the machine and the repositories.
- [Installation](install.md): from a machine with Docker to a finished job.
- [Configuration](configuration.md): each field, its default, and when it takes effect.
- [Operations](operations.md): start, stop, update, watch, copy, restore and remove an
  instance, and what to do for each thing that needs a person.
- [Commands](cli.md): each command with its exit codes and its options, as its help says them.
- [Status document](status-api.md): each field and code of `status --json`, with
  [its schema](status-v3.schema.json).
- [Upgrade from 1.x](upgrade-from-1.x.md): the whole move, and the way back.

## Write workflows for it

- [Workflows](workflows.md): which words get which machine, what a job finds there, and what
  an image of your own must have.

## Change it

- [Architecture](architecture.md): what the programs are made of.
- [Architecture decision records](adr/README.md): what limits the code, and why.
- [Continuous integration](maintainers/ci.md): what each check proves, and where it runs.
- [Repository settings](maintainers/repository-settings.md): what of GitHub the repository
  rests on.

The [security policy](../SECURITY.md), the [support policy](../SUPPORT.md) and the
[contribution guide](../CONTRIBUTING.md) are at the root of the repository, where GitHub looks
for them.
