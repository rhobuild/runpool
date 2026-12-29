# Support

Runpool is open-source software with no service commitment. What follows is where to
ask, and what the project can answer for. [The security policy](SECURITY.md#supported-versions)
says which release receives the corrections.

## Where to ask

| You want to | Use |
| --- | --- |
| Report a bug | A GitHub issue, with what `runpool doctor` and `runpool status` print |
| Report a vulnerability | [The security policy](SECURITY.md), and never a public issue |
| Know whether something is supported | This page, then an issue |
| Propose a change | [CONTRIBUTING.md](CONTRIBUTING.md) first |

## What is supported

[What the machine needs](docs/install.md#what-the-machine-needs) has the requirements.
Within them, this is what the runs of this repository try, and what is accepted and none
of them has tried. `runpool doctor` asks your own machine and your own GitHub, so it tells
in one command whether they serve.

| | Tried | Accepted, and not tried |
| --- | --- | --- |
| Docker Engine | 29.10.1 and 29.10.2, from Docker's own packages | A later one, the package of a distribution, the driver `cgroupfs`, and its firewall by nftables |
| System | Ubuntu 24.04 and 26.04, on amd64 and arm64 | Another distribution of Linux |
| Where GitHub is | github.com | A host of ghe.com, and GitHub Enterprise Server |
| Who may ask for jobs | A repository, with whole jobs. An organization, with the calls that Runpool makes to GitHub | An enterprise |
| Credential | A GitHub App | A personal access token |

[The engines by their exact version](docs/maintainers/ci.md#the-engines-by-their-exact-version)
has the table of the machines. The runs that ask the real GitHub are
[weekly or started by a person](docs/maintainers/ci.md#what-asks-the-real-github).

## What is not supported

- **Jobs that you would not trust with root on the machine,** such as those of a pull
  request from a stranger. The [threat model](docs/threat-model.md) says why.
- **Docker Engine older than 29.10.1.** Runpool warns of it, since a distribution may carry
  the corrections under an older number, and serves for as long as its check of the machine
  passes.
- **A Docker that does not run as root, and another engine,** such as Podman.
  [The decision](docs/adr/2026-12-25-docker-engine-29-is-the-one-engine.md) says what each
  one lacks.
- **A Docker with `userns-remap`,** which by itself
  [puts no container on the network of the machine](docs/adr/2026-12-26-the-controller-is-on-the-network-of-its-machine.md).
- **A machine with Windows or macOS,** and an architecture other than amd64 and arm64.
- **A graphics card or another device as a part of a profile.** A profile gives processors,
  memory, swap and processes.
- **A service other than GitHub Actions.**
- **A second controller that waits to take the place of the first.** One controller serves a
  state, and another one refuses to start on it.
