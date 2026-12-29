# Upgrade from 1.x

How to move a machine from a published 1.x to version 2, and what changes for the workflows that use it.

Version 2 is a new instance. It takes nothing of the state of 1.x, and `runpool migrate` translates the
configuration. So 1.x leaves the machine by its own `uninstall`, and version 2 starts on an empty volume.

- Most workflows stay as they are: a job asks for the same word and gets the same size.
  [What changes in a workflow](#what-changes-in-a-workflow) has the exceptions.
- [New jobs wait](#how-long-jobs-wait) from the stop of 1.x until version 2 has checked the machine.
- [The way back](#go-back-to-1x) is one command until 1.x is uninstalled, then a new start of 1.x, and it brings no new jobs.

The commands for 1.x are those of 1.3.0 and its Compose file. Its [runbook](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/runbook.md)
and its [deployment page](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/deployment.md) say more of each.

## What changes for the operator

| What | In version 2 |
| --- | --- |
| Tiers | They are [profiles](configuration.md#profiles). The name of a profile is the whole word that a job asks for, and it may have labels too |
| How many jobs run at once | As many as fit beside the [`reserve`](configuration.md#reserve). No field has a number of jobs |
| Configuration | It is always a file, with `apiVersion: runpool.rhobuild.com/v2`. No variable takes the place of a field |
| Secrets | Each one is in a file. A new one is read [with no restart](configuration.md#what-takes-effect-when) |
| Places of the files | `config.yaml` and the folders `secrets` and `files` are [beside `compose.yaml`](install.md#the-files), unless a variable of the Compose file names another place |
| Docker | Engine 29.10.1 is the oldest that is supported. An older one is not refused, and `doctor` warns of it |
| Network of the controller | It is on [the network of the machine](operations.md#the-network-of-the-machine), and opens a port there while it checks the machine |
| Images | There is one image of Runpool, and none for jobs. A job runs in GitHub's image of the runner, or in [one of yours](workflows.md#an-image-of-your-own) |
| Program | It comes in that image alone, as `/runpool`. The service of the Compose file is `runpool` |
| Stop | [`docker compose down`](operations.md#stop), since a stopped container starts again with Docker |
| A job whose end is not known | None is held for a person to decide. What needs a person is in [`attention`](status-api.md#attention-codes) |

### The commands of 1.x

Version 2 ends with 2 for a command or an option of 1.x that it does not have, and says no more than that it does not
know it. This table has what takes the place of each, so look here for those of your scripts, timers and health checks.
[Operations](operations.md#commands) says how to run a command in the container.

| Command of 1.x | In version 2 |
| --- | --- |
| `serve`, and `doctor` or `uninstall` with no option | The same words |
| `config validate --file PATH` | `doctor --config-only --config PATH` |
| `config effective` | None. Each default is in [Configuration](configuration.md#fields) |
| `doctor --json` | `doctor`, which writes text and ends with 1 when something is wrong or could not be looked at |
| `healthcheck` | [`status --alive`](status-api.md#--alive) |
| `healthcheck --mode=readiness` | [`status --check`](status-api.md#--check), which ends with 1 for anything that needs a person |
| `status`, `status --json` | The same words. [The document is another one](#programs-that-read-runpool) |
| `attempts` | None |
| `cleanup` | None. The controller removes what its runners leave |
| `gc` | None. The controller forgets its history after [`history.maxAge`](configuration.md#fields), and only `uninstall` removes a cache volume. The limits of `cacheVolumes` are [not applied yet](configuration.md#cachevolumes) |
| `uninstall --confirm=ID --delete-scale-sets` | [`uninstall --confirm ID --scale-sets delete`](operations.md#uninstall) |
| `uninstall --confirm=ID` | `uninstall --confirm ID --scale-sets keep`. With neither word it ends with 2 |
| `version`, `version --json` | `--version`, in one line of text. `status --json` has the version too |
| `version --check-release` | None |
| `completion` | None. The program is in an image alone |

## What changes in a workflow

| What | In version 2 | What to change |
| --- | --- | --- |
| The word in `runs-on` | It stays, but for [some words](#a-word-that-no-profile-may-have). A job may also ask for [several](workflows.md#ask-for-a-runner), which the profile has as labels | Those words |
| Way to the internet | A gateway with no proxy. Runpool sets no `HTTP_PROXY`, `HTTPS_PROXY` or `NO_PROXY`, and [any port is open](workflows.md#what-a-job-reaches) | Take out what gives a tool the address of the proxy |
| A closed address | The connection fails with `No route to host`, and no proxy answers 403 | A step that looks for the 403 |
| Docker of the job | It listens at `/var/run/docker.sock`, and `DOCKER_HOST` is not set | A step that reads `DOCKER_HOST`, or mounts `/run/runpool-docker/docker.sock` |
| Programs | [Those of GitHub's image](workflows.md#programs), without `iptables`, `iproute2` and `uidmap` | Install in the job what it needs of these, or use an image of your own |
| `/cache` | [As before](workflows.md#the-cache-volume), and empty at first | Nothing |

### A word that no profile may have

A tier had one word in each target, its `scaleSetName`, which is `runpool-` and the id of the tier when the file says
none. `migrate` writes a profile for each word of a tier, and makes the word its name, but for these:

| The word | Profile that `migrate` writes | Workflows |
| --- | --- | --- |
| Is false of the machine, such as `windows`, or `arm64` on an x64 machine | `runpool-` and the id of the tier | Have to ask for the new name |
| Is one of GitHub's own machines, such as `ubuntu-latest`, and an address of github.com or ghe.com has it | The same | Have to ask for the new name |
| Is true of other runners too, such as `linux`, `x64` or `self-hosted` | The same, with the word as a label | Stay as they are |
| Has more than 40 characters, or belongs to two tiers | The same, with the word as a label | Stay as they are |

A new name is cut at 40 characters, and ends in `-2`, `-3` and so on when another profile has it. `migrate` names each
word that workflows have to change, and what to write:

```text
/etc/runpool/config.yaml:11:23: targets[0].tiers[0].scaleSetName: no profile may have this word, since GitHub gives the jobs that ask for it to machines of its own: the workflows that ask for it have to write runpool-standard in runs-on
```

## Before you begin

- **Update Docker** to 29.10.1 or later while no job runs, since a restart of Docker may end them. The end of step 4 is
  such a moment.
- **Keep the folder of 1.x as it is,** with `compose.yaml`, the value of `RUNPOOL_IMAGE`, `config.yaml` and
  the secrets. Its `uninstall` needs all of them, and so does the way back.
- **Give version 2 a folder of its own,** with [its two files](install.md#1-get-the-files). The same page says
  [what the machine needs](install.md#what-the-machine-needs). Where a platform has one folder for both, use
  [the steps that version 2 prints](#when-version-2-finds-1x), after steps 1 to 3 of this page.
- **Keep the variables of the two apart.** The Compose file of version 2 reads `RUNPOOL_CONFIG_PATH` and
  `RUNPOOL_CREDENTIALS_PATH`, as that of 1.x does, and [the one of the repository](install.md#the-image) also
  `RUNPOOL_IMAGE`. When the shell has them for 1.x, version 2 gets the files and the image of 1.x. Write what 1.x needs
  of them in a file `.env` beside its `compose.yaml`, and take them out of each shell in which you type a command of
  this page:

  ```bash
  unset RUNPOOL_IMAGE RUNPOOL_CONFIG_PATH RUNPOOL_CREDENTIALS_PATH
  ```

- **See the name of the project of 1.x** with `docker compose ls --all`. It is `runpool`, unless a platform gives it
  another one. Then version 2 has to keep that name: write `COMPOSE_PROJECT_NAME=NAME` in the file `.env` beside the
  `compose.yaml` of each of the two, and `NAME_runpool-state` for the volume. Each `docker compose` with no `-p`, of
  this page and of the others, is then of that project. Without that line, `docker compose up -d` starts a second
  controller on an empty volume.

Never let both controllers run on one machine: each would give to jobs all the room beside its own reserve.

## Steps

The first three change nothing of 1.x, which goes on with its jobs. Their project `runpool-check` gives them
an empty volume, since version 2 refuses [the volume of 1.x](#when-version-2-finds-1x).

### 1. Translate the configuration

On the machine that will run version 2, in its folder, put a copy of the `config.yaml` of 1.x and of its secrets. 1.x
has them where its `RUNPOOL_CONFIG_PATH` and `RUNPOOL_CREDENTIALS_PATH` say, or else in the folder `../files/runpool`,
counted from its `compose.yaml`. Here `OLD` is that folder:

```bash
test ! -e secrets && sudo cp -a OLD/config.yaml config.yaml && sudo cp -a OLD/credentials secrets
```

`-a` keeps the owner and the mode that [a secret needs](configuration.md#credentials). When `secrets` is there already,
the `test` stops the command, so that a second use writes over nothing.

When 1.x runs by its variables and has no file, `runpool config effective` of 1.x, with the same variables, prints one.
It names the variable of a secret, and never the secret. While the container of 1.x runs, use this in the place of the
command above. `migrate` then prints the commands that make each file in `secrets`:

```bash
test ! -e secrets && docker exec CONTAINER runpool config effective > config.yaml && sudo mkdir secrets
```

Then translate the copy:

```bash
docker compose pull && test ! -s config-2.yaml &&
docker compose -p runpool-check run --rm -T runpool migrate > config-2.yaml
```

Never send the output over the old file: the shell empties it before it is read. Here the `test` stops the command when
`config-2.yaml` has something already, such as your corrections. To have it written anew, delete it first. `migrate`
changes no file and reads no secret. It ends with 1 when the new file needs a correction before version 2 takes it. It
also does when the old file has something that it cannot read for certain, such as an anchor or an unknown field: then
it says where, and translates nothing.

### 2. Correct the new file

`migrate` says on the screen what a person has to look at, by the lines of the old file, and which fields have no
place any more:

```text
Look at this, by the lines of the old file:

/etc/runpool/config.yaml:19:16: scheduling.parallelism: no number limits how many jobs run at once now, neither of all nor of a tier, which had 1 when it said none: as many run as fit beside the reserve, so raise the reserve to have fewer
```

| It tells of | What to decide |
| --- | --- |
| `parallelism` | Whether more jobs at once are too many. If so, raise `reserve` |
| `unsafePublicRepositories` | Whether an entry has a public repository. [Read this first](configuration.md#targets) |
| A job that reaches any port | What no job may reach. Name it in [`network.denyCIDRs`](configuration.md#network) |
| `allowPrivateCIDRs` with a range | Which services of this machine, of its containers or of its cloud a job needs. Each needs [an entry of its own](configuration.md#private-addresses) |
| `denyCIDRs` with a part of `allowPrivateCIDRs` | Whether what it wrote is right. A denial wins now, so only the rest of the range is denied |
| `unsafe-open-egress` | What a job needs of this machine, as above, and whether there is room for the gateway that each job has now |
| `softEmergencyFreeBytes` | Whether `reserve.freeDisk` is right. It has the larger of the two |
| A `runnerGroup` that is not there | Whether `Default` is the group of that organization or enterprise |
| A secret from a variable, or one for two hosts | Nothing. Make each file, with the commands that it prints. An App of a second host has numbers of its own to write |
| The permissions of a secret | Whether to correct the file and take out `unsafeFilePermissions` |
| `capsuleImage` | Which programs the jobs need. Build [an image](workflows.md#an-image-of-your-own) with them, and name it in `image` |
| A word that no profile may have | Who changes [the workflows](#a-word-that-no-profile-may-have), and when |
| A value past a limit | Whether the nearest one, which it wrote, is enough |

The comments of the old file do not come along. Put the new file in the place of the copy:

```bash
test -s config-2.yaml && mv -f config-2.yaml config.yaml
```

### 3. Check it

```bash
docker compose -p runpool-check run --rm runpool doctor --config-only
```

Correct each line that begins with `bad` or `not looked at`, until it ends with 0. Without `--config-only` it also asks
GitHub by the credentials, and checks the machine for some minutes in the room of one small job. Do that while 1.x has
little work. It warns of the instance of 1.x, which leaves in step 6. At the end remove the volume of the check:

```bash
docker compose -p runpool-check down --volumes
```

### 4. Stop 1.x

From here on new jobs wait. In the folder of 1.x:

```bash
docker compose stop controller &&
docker ps --filter label=io.runpool.role=capsule --format '{{.Names}}  {{.Status}}'
```

The stop takes up to two and a half minutes, and the jobs that run go on. Repeat the second command until it
prints nothing. A line may also be a runner with no job, which may never end by itself: when GitHub shows no job
that runs on this machine, go on.

### 5. Save the state

This is for the history of 1.x. `docker volume ls --quiet --filter name=runpool-state` prints the name of the
volume. When `RUNPOOL_STATE_DIR` names another folder, use what `compose.yaml` of 1.x mounts there.

```bash
(set -C; docker run --rm -v runpool_runpool-state:/state:ro busybox tar -czf - -C /state . > runpool-1.x.tgz)
tar -tzf runpool-1.x.tgz | grep runpool.db
```

The second command has to print `runpool.db`, and no error. When it does not, nothing was saved: delete that file, and
use both again. By `set -C` the first command writes over no archive that is there already, and says so. When 1.x has
run jobs since that one was made, give it another name and use both again.

### 6. Uninstall 1.x

This deletes nothing. It prints the id of the instance, which the next command needs, and what would go:

```bash
docker compose run --rm controller uninstall --delete-scale-sets
```

The second command deletes the containers, networks and caches of 1.x, its scale sets at GitHub, and its history. A
runner that is still there ends, and its job with it. Then the containers of the project go, and the volume:

```bash
docker compose run --rm controller uninstall --confirm=ID --delete-scale-sets &&
docker compose down --remove-orphans &&
docker volume rm runpool_runpool-state
```

When it stops before it says `uninstall complete`, use all three again. Never remove the volume before that: until then
it alone knows what is left. Once the volume is gone do not type them again: the `uninstall` would make a new volume
with a new state of 1.x, on which version 2 [refuses to start](#when-version-2-finds-1x). If you did, and have not
started version 2, `docker volume rm runpool_runpool-state` removes it.

[Cleanup and uninstall](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/runbook.md#cleanup-and-uninstall) says what stays, such as the images and the secrets.

### 7. Start version 2, and see that a job runs

In its folder:

```bash
docker compose up -d
docker compose exec runpool /runpool status
```

`status` says that no job begins yet, until the image of the jobs is there and the machine is checked. Then run a
workflow that asks for a profile. *Set up job* in its log has the name of the runner, which begins with that of the
profile, as in `runpool-standard-b7f3-rstvwxyz`. `docker compose exec runpool /runpool status --check` prints nothing
when all is well. See also at GitHub whether a job from before step 6 is still queued: when it does not start, cancel it
and run it again.

**From here on type no `docker compose` in the folder of 1.x,** except to [go back](#go-back-to-1x): its project and its
volume have the same names. `up` would start 1.x beside version 2, and `down --remove-orphans` would remove the
controller of version 2.

## How long jobs wait

Steps 1 to 3 stop nothing. From step 4 on, a new job waits for all of these:

- the longest job that still runs. Its `timeout-minutes` ends it, 360 unless the workflow says another. The `jobTimeout`
  of a tier ends nothing while 1.x is stopped;
- the uninstall, which gives up after ten minutes and goes on when it is used again;
- the first start of version 2, some minutes: it pulls the image of the jobs, tries it and checks the machine.

What becomes of it depends on when it began to wait:

- **After step 6,** it starts by itself once version 2 has a profile with its word. GitHub cancels one that has waited
  for [24 hours](https://docs.github.com/en/actions/reference/limits).
- **Before that,** it waits for a scale set of 1.x, and may have to be run again. The first command of step 6 counts
  those that 1.x took and did not begin, as `attempts waiting for a lease`.

A workflow with its word in a variable can use [GitHub's machines](workflows.md#a-way-back-to-githubs-machines) meanwhile.

## What is not carried over

| What | Why | What to do |
| --- | --- | --- |
| The state | 1.x keeps deliveries, attempts and leases, and version 2 keeps runners. A translation would have to guess how a job ended that had not | Let the jobs end in step 4 |
| The history | It is in that state, and version 2 does not read a saved one | Keep the archive of step 5, which 1.x reads |
| The caches | The state of 1.x alone knows whose each one is, and its `uninstall` deletes them | Nothing. The first jobs fill them again, and take longer |
| The scale sets | Version 2 names them in another way, and gives them the labels of the profile | Nothing. It makes its own |
| Images built from the capsule of 1.x | Version 2 copies what it needs into the container of a job, whose image has [what a runner needs](workflows.md#what-the-image-must-have) | Build them from GitHub's image |

## Go back to 1.x

**Since 25 December 2026, GitHub gives no jobs to the runner in the image of 1.3.0,** the latest release of 1.x, and that
runner does not update itself. So the way back brings the history of 1.x and its state, and no new jobs.

| When | How |
| --- | --- |
| Before the second command of step 6 | In the folder of 1.x: `docker compose start controller`. It goes on with its state, its caches and its scale sets |
| After it | Finish step 6, uninstall version 2 if it has started, and start 1.x as a new instance |

[Uninstall version 2](operations.md#uninstall) with `--scale-sets delete` and with its volume: both have a volume of the
same name, and scale sets for the same words. Then use `docker compose up -d controller` in the folder of 1.x. It makes
its scale sets again, with no history and no caches. To have the history back, use this there in its place, which first
puts the archive of step 5 into the new volume. 1.x then also tries again what it had taken and not begun:

```bash
docker run --rm -i -v runpool_runpool-state:/state busybox sh -c \
  'test -z "$(ls -A /state)" && tar -xzf - -C /state' < runpool-1.x.tgz &&
docker compose up -d controller
```

It stops, and starts nothing, when the volume has something in it already.

A workflow that asks for several words, or for a name that is no `scaleSetName`, has to ask for the word of a tier again.

When you give up the way back, delete the folder `credentials` of 1.x, unless version 2 reads its secrets there: it has
a second copy of each one.

## Programs that read Runpool

Neither version serves metrics: the figures come from `status --json`. Its document has `schemaVersion: 3`, names in
`camelCase`, and [a page of its own](status-api.md). It asks neither Docker nor GitHub.

| In the document of 1.x | In version 2 |
| --- | --- |
| `api_version` | `schemaVersion`, a number |
| `served` | `controller`: `running`, `stopped` or `never_started` |
| `instance` | `instance`, of another form |
| `host_topology`, `schema_version`, `state_dir`, `detail`, `scheduling.mode`, each `parallelism` | None |
| `scheduling.active` | `runners` of each entry of `scaleSets`, a number |
| `scheduling.available` | `fitsNow` of each entry of `scaleSets`, and what `host` says of processors, memory and swap |
| `scheduling.queued` | None. `assignedJobs` of `scaleSets` counts the jobs that GitHub gave, with those that run |
| `scheduling.tiers[].capsule_image`, `capsule_image_error` | `runnerImages[]`, with `reference`, `profiles` and `error` |
| `disk_pressure` | `host.disks`, and `host.admission` with the code `disk_low` or `disk_unmeasured` |
| `egress_sandbox` | The entry `network` of `loops`, and the codes `networks_unread` and `gateway_failed` in `attention` |
| `bindings[]` | `scaleSets[]`, with `lastContactAt` and `error`, and `unservedTargets[]` |
| `leases[]`, `released_total` | `runners[]`, with `history.last` for those that are over, and `history.total` |
| `cache_lanes` | `cacheVolumes` |
| `manual_review`, with its total and its cursor | None. `attention` has what needs a person |
| `containers`, `networks`, `volumes`, `discrepancies`, `engine_error` | None. `uninstall` with no option lists what the instance has, and changes nothing |

- **An alarm** that looks into the document is one command now: [`status --check`](status-api.md#--check) prints a line
  for each thing that needs a person, and ends with 1 when there is one.
- **What reads the log, or finds containers by their labels,** has to be written again. Both have other words, and
  [may change in any version](operations.md#what-a-version-number-promises).

## When version 2 finds 1.x

Version 2 refuses to start when it finds one of these. It ends with 1, has changed nothing, and prints the steps. After
`docker compose up -d` they are in `docker compose logs runpool`, more than once, since Docker starts the container
again each time it ends:

- `runpool.db` in its volume, which is the state of 1.x;
- `apiVersion: runpool.rhobuild.com/v1` in the configuration;
- a variable of 1.x in its environment, such as `RUNPOOL_TIER`. It names each one, and what takes its place.

The printed steps suit what it found, and end where this page ends: with version 2 in the project of 1.x, on an empty
volume. **They translate and check the configuration only after 1.x is gone,** when jobs already wait and the way back
is a new start of 1.x. So do [steps 1 to 3](#steps) first, in another folder, and have the new `config.yaml` ready. The
printed steps are for one folder, whose `compose.yaml` is first that of 1.x and then that of version 2:

- **The files of 1.x may stay where they are.** Version 2 looks for `config.yaml` and the folder `secrets` beside its
  `compose.yaml`, and Docker does not start its container without them. 1.x looked for `config.yaml` and the folder
  `credentials` in `../files/runpool`. So when these two are not set, move both beside `compose.yaml`, the folder as
  `secrets`, or set them where `RUNPOOL_IMAGE` is set. The translated file then takes the place of the old one:

  ```text
  RUNPOOL_CONFIG_PATH=../files/runpool/config.yaml
  RUNPOOL_CREDENTIALS_PATH=../files/runpool/credentials
  ```

- **With the [Compose file of the repository](install.md#the-image)** `RUNPOOL_IMAGE` has to name the image of version 2
  from the step that puts that file in place.

When the volume also has `state.db`, the state of version 2, the steps keep it: follow them, and do not remove that
volume.
