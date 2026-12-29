# Runpool

[![CI](https://github.com/rhobuild/runpool/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/rhobuild/runpool/actions/workflows/ci.yml)
[![CodeQL](https://github.com/rhobuild/runpool/actions/workflows/codeql.yml/badge.svg?branch=main)](https://github.com/rhobuild/runpool/actions/workflows/codeql.yml)
[![Go](https://img.shields.io/github/go-mod/go-version/rhobuild/runpool?logo=go&logoColor=white&color=00ADD8)](go.mod)
[![Docker Engine](https://img.shields.io/badge/Docker_Engine-%E2%89%A529.10.1-2496ED?logo=docker&logoColor=white)](docs/install.md#what-the-machine-needs)
[![SQLite](https://img.shields.io/badge/SQLite-durable_state-003B57?logo=sqlite&logoColor=white)](docs/architecture.md)
[![License](https://img.shields.io/github/license/rhobuild/runpool)](LICENSE)
[![Release](https://img.shields.io/github/v/release/rhobuild/runpool)](https://github.com/rhobuild/runpool/releases)

> [!IMPORTANT]
> Version 2 is being built on this branch, and is not released yet. Since
> 25 December 2026, GitHub gives no jobs to the runner in the image of 1.3.0,
> the latest release.

Runpool runs self-hosted runners of GitHub Actions on one Linux machine with
Docker, and without Kubernetes. Each job gets a runner of its own, in a container
that has its own Docker and is removed after it. As many jobs run at once as fit
in the machine by the size that you give them, and the others wait at GitHub.

## How it works

```mermaid
flowchart LR
    github["GitHub Actions"] <-->|"jobs that wait, new runners"| controller["Controller"]
    controller -->|"makes and removes"| job["Container of one job:<br/>runner and its own Docker"]
    controller -->|"makes and removes"| gateway["Gateway of that job"]
    job -->|"all that it sends"| gateway
    gateway -->|"public addresses alone"| internet["Internet"]
    state[("State")] --- controller
    cache[("Cache volume")] -. "optional" .- job
```

The controller is one container, which Docker Compose starts. It calls GitHub and
Docker, and needs no domain and no open port. One file says which repositories it
serves and which machines a job can ask for.

## What it promises

- **Each job begins clean:** a new runner, a new Docker and a new workspace.
  Nothing stays for the next job but the cache volume of a repository that asks for
  one.
- **A job keeps to its size.** The kernel holds the job and its gateway together to
  the processors, the memory and the processes of its profile, and what you reserve
  for the machine is never given out.
- **A job reaches the internet, and not your networks.** Its gateway refuses private
  addresses and the machine, unless the configuration opens them. No job reaches
  another one.
- **A restart or an update of Runpool ends no job that runs.** The new controller
  goes on with it.
- **Runpool removes only what it made,** which has the labels of its instance.
- **It says what needs a person,** by `runpool status`, with a code for each thing.

## Where it ends

> [!WARNING]
> **A job is as strong as root on the machine that runs it,** and what stands above
> holds for a job that does not use that strength. Give Runpool a machine of its own,
> and only repositories whose authors you would let log in there as root.

- **It does not contain hostile code.** Keep public repositories out, since a stranger
  may open a pull request in them. One gets no jobs until its entry of the
  configuration accepts it.
- **No limit holds the disk of one job.** New jobs wait while little is free, and those
  that run go on.
- **One controller serves one machine,** with Linux on amd64 or arm64 and Docker Engine
  29.10.1 or newer, as root. [Support](SUPPORT.md) says what is tried and what is not
  supported.

Read the [threat model](docs/threat-model.md) before you choose a machine for it.

## Documentation

These pages are of version 2. Those of 1.x are
[at the tag of 1.3.0](https://github.com/rhobuild/runpool/tree/v1.3.0/docs).

| Page | What it has |
| --- | --- |
| [Installation](docs/install.md) | From a machine with Docker to a finished job |
| [Configuration](docs/configuration.md) | Each field, its default and when it takes effect |
| [Workflows](docs/workflows.md) | How a workflow asks for a machine, and what its job finds there |
| [Operations](docs/operations.md) | Update, watch, copy, restore and remove an instance |
| [Commands](docs/cli.md) | Each command, with its options and its exit codes |
| [Status document](docs/status-api.md) | Each field and code of `status --json` |
| [Threat model](docs/threat-model.md) | What is protected, from whom, and what nothing stops |
| [Upgrade from 1.x](docs/upgrade-from-1.x.md) | The whole move, and the way back |
| [Architecture](docs/architecture.md) and [decisions](docs/adr/README.md) | How it is built, and why |

[What a version number promises](docs/operations.md#what-a-version-number-promises)
says which changes break an installation.

## Contributing and security

Read [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request. Report
security issues privately as described in [SECURITY.md](SECURITY.md); never
open a public issue for a suspected vulnerability.

Runpool is maintained by [Rhobuild](https://rhobuild.com) and licensed under
the [Apache License 2.0](LICENSE).
