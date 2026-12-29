# Write a workflow

A job runs on Runpool when a profile holds every word of its `runs-on`. A profile is what the operator
of the machine describes in the [configuration](configuration.md): a size, an image, and the words by
which a job asks for it. He also says there which repositories, organizations and enterprises may ask.

```yaml
name: build
on: [push]
jobs:
  build:
    runs-on: runpool-standard
    timeout-minutes: 30
    steps:
      - uses: actions/checkout@v7
      - run: docker build .
```

`runpool-standard` is the name of a profile. The rest of a workflow is as for any runner of GitHub
Actions. What a job finds in its machine is in [What a job gets](#what-a-job-gets).

A job is as strong as root on the machine that runs it. Use Runpool for workflows that you trust
with that machine, and leave those of public repositories, where a stranger may open a pull request,
on GitHub's machines. The [threat model](threat-model.md) says what holds and what does not.

## Ask for a runner

The examples of this page are for a machine with these lines in its configuration:

```yaml
everyProfile:
  labels: [linux, x64]

profiles:
  - name: runpool-standard
    labels: [standard]
    cpu: 2
    memory: 6GiB
  - name: runpool-large
    labels: [large]
    cpu: 6
    memory: 16GiB
  - name: runpool-java
    labels: [java]
    cpu: 2
    memory: 8GiB
    image: ghcr.io/example-company/ci-java:21
  - name: runpool-java-large
    labels: [java, large]
    cpu: 6
    memory: 16GiB
    image: ghcr.io/example-company/ci-java:21

targets:
  - urls: [https://github.com/example-company]
    runnerGroup: Linux builders
    credential: company
    profiles: [runpool-standard, runpool-large, runpool-java, runpool-java-large]
```

A profile holds its name, its own labels and those of `everyProfile`. **A job goes to a profile that
holds every word of its list,** in any order and with any capitals.

| `runs-on` | Who gets the job |
| --- | --- |
| `runpool-standard` | That profile and no other: a name is of one profile |
| `[runpool-standard, x64]` | The same one, and nobody if it is not on x64 |
| `java` | `runpool-java` or `runpool-java-large` |
| `[java, large]` | `runpool-java-large`, the only one with both words |
| `[java, standard]` | Nobody: no profile has both words |
| `[standard, arm64]` | Nobody here: this machine is x64 |
| `[self-hosted, large]` | Nobody here: no profile has the label `self-hosted` |

- **Use the name when the job needs that size or that image,** and labels when any profile that has
  them will do. When several can take a job, GitHub chooses, and documents no order.
- **Every word is in the configuration.** Runpool adds none by itself, so `self-hosted`, `linux` and
  `x64` work only where the operator wrote them.
- **The words of GitHub's own machines stay GitHub's.** For addresses of github.com and ghe.com the
  configuration refuses `ubuntu-latest`, and each other label of those machines, in a profile.

### A runner group

An organization or an enterprise decides by its
[runner groups](https://docs.github.com/en/actions/concepts/runners/runner-groups) which
repositories may use a machine. A job that names a group goes to the profiles of that group alone.
With labels too, both have to hold:

```yaml
jobs:
  build:
    runs-on:
      group: Linux builders
      labels: [java, large]
```

With `group` and no `labels`, any runner of the group may get the job, of Runpool or not. `labels`
alone is the same as a list: `runs-on: {labels: [java, large]}`. A profile that is offered to a
repository, and not to its organization, has no group to name.

### A matrix

By names, when each run has a profile of its own:

```yaml
jobs:
  test:
    strategy:
      matrix:
        runner: [runpool-standard, runpool-large]
    runs-on: ${{ matrix.runner }}
    steps:
      - run: echo "$RUNNER_NAME"
```

By labels, when one word changes. Here a second machine, of arm64, has the labels `[linux, arm64]`
for every profile, and one profile with the label `standard`:

```yaml
jobs:
  test:
    strategy:
      matrix:
        arch: [x64, arm64]
    runs-on: [standard, "${{ matrix.arch }}"]
    steps:
      - run: uname -m
```

Inside a list, the expression goes in quotes. The word that both machines share is a label: give the
name of a profile to one architecture alone, or a job that asks for the name may get either.

### A way back to GitHub's machines

`runs-on` reads
[variables](https://docs.github.com/en/actions/reference/workflows-and-actions/contexts#context-availability),
so a repository can move with no commit:

```yaml
jobs:
  build:
    runs-on: ${{ vars.RUNNER || 'ubuntu-latest' }}
    steps:
      - run: echo "$RUNNER_NAME"
```

Set the variable `RUNNER` of the repository to `runpool-standard` to use Runpool, and delete it to
go back. A variable of an organization
[is not readable from a private repository on GitHub Free](https://docs.github.com/en/actions/how-tos/write-workflows/choose-what-workflows-do/use-variables):
there, set it in each repository. No expression can say that a machine is busy, so a job never moves
by itself.

## A job that stays queued

GitHub gives no error for a list that nobody holds. The job stays queued, and starts if a profile
with those words appears. After 24 hours
[GitHub cancels it](https://docs.github.com/en/actions/reference/limits). A job that somebody will
take waits in the same way, so look for the reason. `runpool status` and `runpool doctor` are commands
of the operator, and [Commands](operations.md#commands) says how to type them:

| Reason | Where it shows |
| --- | --- |
| No profile has every word | Compare the list with the names and labels in the configuration |
| The profile is not offered to the repository or its organization | `targets` in the configuration |
| The runner group does not admit the repository | The settings of the group at GitHub |
| The machine has no room, and the job starts when others end | `runpool status` |
| The controller does not run, or has just started and still tries the images and checks the machine | `runpool status`, beside *New jobs* |
| The profile is larger than the machine without its reserve, or a file or a variable of it is wrong. Its jobs wait until that is corrected and the controller is restarted | `runpool status`, which names what needs a person |
| The check of the machine failed, the disk is low, the image cannot be used, the repository is public or its runner group lets public ones in, or GitHub refuses the credential or does not answer | `runpool status`, which names what needs a person |

Two tools help to find a wrong word before a job waits for it:

- **`runpool doctor`.** For each profile at each address, a line has the word that gets it, as in
  `runs-on: runpool-java at …`. Others name the labels that alone get more than one profile, and warn
  when `linux` or the architecture is a label of some profiles and not of all.
- **[actionlint](https://github.com/rhysd/actionlint/blob/main/docs/config.md),** in the repository
  of the workflow. It reports a word that it does not know, once the words of the machine are in
  `.github/actionlint.yaml`. It judges each word alone: `[java, standard]` passes, and gets nobody.

```yaml
self-hosted-runner:
  labels: [runpool-standard, runpool-large, runpool-java, runpool-java-large, standard, large, java]
```

The name of the runner tells which profile a job got: it is the name of the profile and two short
codes, as in `runpool-java-b7f3-rstvwxyz`. It is in the log, under *Set up job*, and in the variable
`RUNNER_NAME`.

## What a job gets

| | What it is |
| --- | --- |
| Machine | A new container from the image of the profile, for one job, removed when the job ends |
| User | The one of the image. In GitHub's, `runner`, with `sudo` and no password |
| Size | That of the profile, less a small part for its network |
| Docker | A Docker of its own, empty at the start |
| Network | The public internet, by IPv4. Nobody connects to the job |
| Time | Up to `jobTimeout` of the profile, 8 hours unless it says another |
| Disk | That of the machine, shared with the other jobs, with no limit for each |
| Between jobs | Nothing, but for the [cache volume](#the-cache-volume) of a repository that has one |

The operator may also give variables and files to the jobs of one profile or of all, such as a proxy,
the certificate of a company or a setting of Docker. Any step can read them, so none of them is a
secret: secrets come from GitHub.

### Size

The gateway of the job's network takes 0.5 processors, 128 MiB and 128 processes out of what the
profile says. The runner, its Docker and all the containers of the job share the rest: of `cpu: 2`,
`memory: 6GiB` and `pids: 1024`, they have 1.5 processors, 5.875 GiB and 896 processes.

The processors are a share of time and not a set of cores, so in GitHub's image `nproc` counts all
those of the machine. Give a tool its number of tasks, as in `make -j2`, when it takes it from there.

### Programs

A profile with no `image` uses
[GitHub's image of the runner](https://github.com/actions/runner/pkgs/container/actions-runner). It
has the runner, Docker with `buildx`, `git`, `curl`, `jq`, `unzip` and `sudo`, and not the many
programs of `ubuntu-latest`: neither `docker compose` nor a compiler. A job gets the others by an
action such as `actions/setup-java`, by `sudo apt-get update` and then `sudo apt-get install`, by
`container:` with an image that has them, or by a profile with
[an image of your own](#an-image-of-your-own).

### Docker

`docker run`, `docker build`, `container:`, `services:` and the actions that are a container work
with no setting. All of it is inside the job and leaves with it: an image that one job pulled or
built is not there for the next. What has to stay goes to a registry. The daemon reads
`/etc/docker/daemon.json` of the image, or the one that the operator gives.

### Time

| Limit | Where | Unless it says another |
| --- | --- | --- |
| `timeout-minutes` | The workflow | [360 minutes](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#jobsjob_idtimeout-minutes) |
| `jobTimeout` | The profile | 8 hours. It goes from 1 minute to 120 hours |

The lower one ends the job. For a longer job, raise both, since GitHub does not tell Runpool what
the workflow says. Keep `jobTimeout` higher by some minutes, so that GitHub ends the job and shows why:
it counts from when the runner joins GitHub, which may be about 2 minutes before the job starts.

When `jobTimeout` is over, the runner has one minute to cancel the job and say so. A restart of Runpool
gives a job no more time.

### Disk

No limit holds one job, so a job that fills the disk takes it from the others. While the machine has
less free than the operator reserved, no new job starts, and those that run go on.

### The cache volume

A repository whose entry has `cacheVolume: true` gives its jobs the folder `/cache`, which stays
from one job to the next. Without it there is no such folder. This works in both cases:

```yaml
jobs:
  build:
    runs-on: runpool-java
    steps:
      - uses: actions/checkout@v7
      - name: Use the cache volume, if there is one
        run: if [ -d /cache ]; then echo "GRADLE_USER_HOME=/cache/gradle" >> "$GITHUB_ENV"; fi
      - run: ./gradlew build
```

- **It may be empty.** One volume is of one job at a time. Jobs that run at once have different
  ones, and a job takes the free one that was used last, or a new one.
- **It is of the repository on one machine,** for all its workflows, branches and profiles there. What
  a job of any branch leaves, the next one reads: a release should not trust it.
- **It grows until a job deletes from it.** Runpool does not
  [apply its limits](configuration.md#cachevolumes) yet.
- **It stays as it was left,** with the owner of each file. A container that writes there as root
  leaves files that `runner` changes only with `sudo`.
- **It is not of `actions/cache`,** which keeps its files at GitHub and works too.
- **A job in `container:` has to mount it,** with `volumes: ["/cache:/cache"]`.
- Only an entry of repositories may have it: not one of an organization or an enterprise, and none
  that lets public repositories in.

## What a job reaches

A job is alone in a network of its own, and a gateway decides by address what leaves it.

| Destination | From a job |
| --- | --- |
| The public internet by IPv4: any port, by TCP, UDP and ICMP | Open, but for what the operator denies. `git` over SSH, Maven and Gradle need no setting |
| A service that has only IPv6 | Not reached: a job has no IPv6 |
| Private addresses: `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` | Closed, unless the operator opens them |
| The machine, its networks and its other containers, also with public addresses | Closed, unless the operator opens them |
| The metadata services of clouds, and the other special ranges | Closed, unless the operator opens them in [`allowPrivateCIDRs`](configuration.md#private-addresses). Multicast is always closed |
| The other jobs | Closed, always |

- **For a service of a company,** such as a database or a registry of its own, the operator names
  its address in `allowPrivateCIDRs` of a profile. Ask for that profile by its name: a label may
  give the job to another one, where the address is closed.
- **A refused connection fails at once,** as `No route to host`. It does not wait.
- **A name may resolve and its address be closed.** Names are asked of the servers of the machine,
  which may know private ones. No rule goes by a name.
- **A job has at most 1,024 connections open at once** to what is outside it. The next one is refused.
- **Nothing calls a job.** A service that has to answer from outside, such as a webhook, needs a
  tunnel that the job opens.

These rules, like the limits of size, hold for a job that does not use its strength as root on the
machine.

## Private images

An image is pulled in one of two places, each with its own login:

| Image | Who pulls it | By which login |
| --- | --- | --- |
| The `image` of a profile | The machine, before any job | `imageCredential` in the configuration. No job is given it |
| `container:` and `services:` | The Docker of the job, before the first step | `credentials:` beside the `image`, with a secret of GitHub |
| `docker pull` and `docker build` in a step | The Docker of the job | `docker login` in a step before, with a secret of GitHub |

```yaml
jobs:
  build:
    runs-on: runpool-standard
    permissions:
      contents: read
      packages: read
    container:
      image: ghcr.io/example-company/tools:1.4
      credentials:
        username: ${{ github.actor }}
        password: ${{ secrets.GITHUB_TOKEN }}
    steps:
      - run: cat /etc/os-release
```

A login that a job makes leaves with it.

## An image of your own

Begin from GitHub's image, in its
[newest version](https://github.com/actions/runner/pkgs/container/actions-runner), add what the jobs
need, and end as its user:

```dockerfile
FROM ghcr.io/actions/actions-runner:2.339.1

USER root
RUN apt-get update \
 && apt-get install --yes --no-install-recommends openjdk-21-jdk-headless \
 && rm -rf /var/lib/apt/lists/*
USER runner
```

Push it with a tag, and have the operator name it in `image` of the profile, which takes a tag, a
digest or both, and never a name alone. The image has to be for the architecture of the machine. A
private one needs `imageCredential: images` beside it, and the credential that it names:

```yaml
credentials:
  - name: images
    registry:
      username: example-bot
      passwordFile: /run/secrets/runpool/registry
```

### What the image must have

GitHub's image has all of it, so this matters for one that begins elsewhere:

| It needs | Where |
| --- | --- |
| The runner of GitHub: `run.sh` and `bin/Runner.Listener` | In the `WORKDIR`, which is a path from `/` on |
| `docker`, `dockerd`, `containerd` and `runc` | On its `PATH` |
| The `USER` that runs the jobs, or `root` when there is none | By its name or its number, which `/etc/passwd` has to have. Any but `root` has to be in the group `docker`, to which Docker gives its socket |

- Write `USER runner`, and not `USER runner:runner`: a user with a group has that group alone.
- `ENTRYPOINT`, `CMD` and `HEALTHCHECK` are not used: Runpool starts the runner by itself. The
  variables of the image stay, and those of the profile win over them.
- It needs no program of Runpool and no `iptables`. Runpool puts its own in the folder `/runpool` of
  each job.
- Put no secret in it. Every job reads the whole image.

### How a new version arrives

Before an image serves, Runpool tries it as a job of each profile that names it: it starts two
containers, of which one finds the other by its name, and builds an image. `runpool status` says why
one failed.

| The profile names | What happens |
| --- | --- |
| A tag, `ci-java:21` | The registry is asked when the controller starts and every hour. When the tag has another image, that one is pulled, tried and used for the jobs that come next |
| A digest, `ci-java@sha256:…` | It never changes. A new one is a change of the configuration |

- **When a new image of the tag works for no profile,** the one before it goes on. When it works for
  some, it serves those, and the jobs of a profile that fails in it wait until that is mended.
- **When three runners in a row do not start in it,** before a job finished there, the one before it
  comes back.
- **Another tag or digest in the configuration** has no image before it. The controller reads it when it
  starts, and the jobs of the profile wait until the image was pulled and passed.

**Build it again for each release of the runner.** The runner of a job does not update itself, and
[GitHub gives no jobs](https://docs.github.com/en/actions/reference/runners/self-hosted-runners) to one
that is 63 days behind a newer version, or that lacks a security update which GitHub calls critical.
