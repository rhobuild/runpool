# Operations

How to keep an instance of Runpool running: start, stop, update, go back, watch, repair and remove
it. [Installation](install.md) and the [configuration](configuration.md) have pages of their own.

The commands below run in the folder of the Compose file of the installation, whose project and service are
`runpool`. When a platform gave the project another name, [write it in `.env`](upgrade-from-1.x.md#before-you-begin)
first. Some commands name the volume, `runpool_runpool-state`. See with `docker volume ls` whether yours has
that name: for a name that is not there Docker makes an empty volume, and does not say so.

## Commands

| Command | What it does | Ends with 1 |
| --- | --- | --- |
| `status` | Prints a page for a person: what needs attention and what to do | When it could not read the state |
| `status --check` | Prints one line for each thing that needs a person, and nothing when all is well | When there is a line, or it could not read the state |
| `status --json` | Prints [a document](status-api.md) with all that is known | When it could not read the state |
| `status --alive` | Says whether every part of the controller gives signs of life. It is the health check of the container | When one gives none, or it could not read the state |
| `doctor` | Judges the configuration, the machine and what GitHub has, before a controller serves | When something is wrong or could not be looked at |
| `uninstall` | Shows what the instance has. With `--confirm` it removes it | When it could not read or remove all |

A wrong word or option gives 2. The [command reference](cli.md) has every option, and
[a table](upgrade-from-1.x.md#the-commands-of-1x) what takes the place of the commands of 1.x.

The program is `/runpool` in its image, which has no shell. While the controller runs, use its
container. While it does not, make a container for the command:

```bash
docker compose exec runpool /runpool status
docker compose run --rm runpool status
```

Both are on the network of the machine, as the service is. From any other network `status` takes the
controller for stopped, `doctor` says that its container is wrong, and `uninstall --confirm` refuses
to work. `status` asks neither Docker nor GitHub, so it answers while they do not.

## Start

```bash
docker compose run --rm runpool doctor
docker compose up -d
docker compose logs -f runpool
```

`doctor` is optional. It takes some minutes while no controller runs, since it checks that the
machine keeps a job in: it starts containers, opens a port, and removes all of them at its end.

The controller makes the same check once in each start, before its first job. The check waits for the image
of a profile and for the room of a small job. Until it has passed, new jobs wait at GitHub and `status`
says so. The jobs of an address also wait until GitHub answers about it, or is found to give no answer.

A controller that cannot start says why in its log and ends with 1, and Docker starts it again. A
wrong configuration is found before anything is opened, so it leaves the machine as it was.

The controller reads the configuration when it starts, and
[a new secret needs no restart](configuration.md#what-takes-effect-when). After a change:

```bash
docker compose run --rm runpool doctor --config-only &&
docker compose restart runpool
```

## Stop

```bash
docker compose down
```

This removes the container of the controller and keeps its volume. Use it, and not
`docker compose stop`, to put a controller out for good: the service has `restart: always`, so
Docker starts a stopped container again when Docker itself starts. Never add `--volumes`, which
deletes the state, except after an [uninstall](#uninstall).

A stop closes the sessions at GitHub and takes up to 40 seconds. Docker gives a container 10 seconds
by itself, so the service has `stop_grace_period: 45s`. Keep it.

## What happens to the jobs

Each job runs in containers of its own, beside the controller, and the next controller takes it up again.

| Event | Jobs that run | New jobs |
| --- | --- | --- |
| `docker compose down` or `stop` | Go on | Wait at GitHub. A runner that was already waiting for a job may still get one |
| `docker compose restart`, or `up -d` after an update | Go on | Wait until the new controller has checked the machine |
| The controller is killed | Go on | The same, and about a minute more until GitHub lets go of the old session |
| Docker is restarted or killed, with `live-restore` | Go on | Go on once Docker answers. The controller runs on |
| Docker is restarted or killed, without `live-restore` | End with exit code 143 | Wait until Docker has started the controller, and it has checked the machine |
| The machine restarts | End | The same |
| `uninstall --confirm` | Nothing is removed while one runs, unless `--stop-jobs` is given | Are not served any more |

While no controller runs nobody ends a job at its `jobTimeout`, removes the containers of the jobs
that ended, or closes to the running jobs a network that the machine joins. The next controller does
all three.

### live-restore

`live-restore` is a setting of Docker, and it is off by default. Turn it on, so that a restart of
Docker ends no job. Add it to `/etc/docker/daemon.json`, beside what that file has:

```json
{ "live-restore": true }
```

```bash
sudo systemctl reload docker
```

Runpool works with both values and never changes this one. `doctor` warns when it is off. The controller notices
the change, ends, and is started again by Docker; the jobs go on. Docker says [for which updates of its
own](https://docs.docker.com/engine/daemon/live-restore/) it keeps the containers running.

### When the controller ends by itself

It does so in three cases, and Docker starts it again: a part of it has stood still for ten minutes,
Docker has given no answer for ten minutes, or Docker or the machine is not what it was at the
start, as after an update of Docker. The log has the reason, and the jobs go on.

This needs `restart: always`. With another policy the controller warns in its log that Docker may leave it stopped. The
health check alone starts nothing: Docker marks a container as `unhealthy` and leaves it as it is.

## Update

Each release has a `compose.yaml` of its own, which [names its image](install.md#the-image). Put it in the place of
yours, which stays under another name, and write in it what you had changed in yours:

```bash
curl -fL -o compose-new.yaml https://github.com/rhobuild/runpool/releases/latest/download/compose.yaml &&
mv compose.yaml compose-$(date +%Y%m%d-%H%M%S).yaml && mv compose-new.yaml compose.yaml
```

Then start it. When a step fails the next ones do not run, and the former controller goes on:

```bash
docker compose pull &&
docker compose run --rm runpool doctor --config-only &&
docker compose up -d
```

A newer version may keep the state in another form. Its controller moves it when it starts, wholly or not at all, and
first copies the former one to `before-form-N.db` beside it, where `N` is the number of the new form. That needs free
disk of up to almost three times the size of the state. Only the last copy stays.

### Go back

Take out of the configuration [each field that the former version does not know](configuration.md#how-the-file-grows).
Put its `compose.yaml` back, and use the last three commands of an update. When the form of the state did not change,
that is all.

When it did, the former version refuses the state and changes nothing. Its log names the copy, when there is one that
it can open. To use it, which loses all that was recorded since, put its name in both places of the second command:

```bash
docker compose down &&
docker run --rm -v runpool_runpool-state:/state busybox sh -c \
  'cd /state && ls before-form-2.db && rm -f state.db state.db-wal state.db-shm && mv before-form-2.db state.db' &&
docker compose up -d
```

When the copy is not there, nothing is deleted, and the controller stays stopped until `docker compose up -d`.
[An older state](#copy-and-restore) says what this does to the jobs.

## Watch

`status --check` is made for a timer. It prints nothing while all is well, so `cron` sends mail only
when something needs a person. With the folder of your Compose file:

```text
*/10 * * * * cd /srv/runpool && docker compose exec -T runpool /runpool status --check
```

While the container does not run, `docker compose` itself fails and says so, which `cron` sends too.
Each line has a code, what it is about, a message, and since when:

```text
credential_refused: https://github.com/acme: read the number of the address: the credential is refused: 401 Unauthorized: Bad credentials, since 2026-12-29T09:14:05Z
```

## Codes of attention

These tables say what to do. The [status document](status-api.md#attention-codes) says what each code is
about and when it is told. Unless a row says otherwise the controller goes on trying, and the code leaves
once the cause is mended. A change of the configuration needs [a restart](#start).

### The controller

| Code | What to do |
| --- | --- |
| `controller_stopped` | Start the controller, and see in its log why it ended. When it does run, use the command in its container |
| `store_failing` | Make room on the disk of the state, and see in the log what the state refuses. Or another program has the name of the instance: wait for the `uninstall` that is at work, or stop the controller that has [a copy of the state](#copy-and-restore) |
| `loop_stopped` | Restart the controller, and see in its log why that part gives no sign of life |
| `loop_failing` | Correct what the message says |
| `starting` | See in the log what the controller waits for, or why it ends again and again |
| `config_invalid` | Correct the file, or the profile that is named, try it with `doctor`, and restart the controller. Until then a controller that runs goes on with what it read before |

### The machine

No new job begins while one of these is told of the whole machine. The jobs that run go on.

| Code | What to do |
| --- | --- |
| `disk_low` | Make room; [Disk](#disk) says how. When it names an image, that image alone waits, since its pull left too little room |
| `disk_unmeasured` | Repair the disk or the folder in the message |
| `networks_unread` | See whether Docker answers, as with `docker network ls`. While the networks of the machine are not known, nobody can close them to a job |
| `isolation_unchecked` | Correct what the message says. The machine is checked again within ten minutes |
| `isolation_failed` | A job could reach what it must not, or pass its limits. Correct Docker, the kernel or the firewall, as the message says. The machine is checked again within ten minutes, or at once after a restart of the controller |

### GitHub

| Code | What to do |
| --- | --- |
| `credential_refused` | Put a valid secret in its file, which is read again by itself, or correct the address: GitHub refuses one that is not there too |
| `runner_group_missing` | Make the runner group at GitHub, or name another one in `runnerGroup` |
| `public_repository` | Make the repository private at GitHub, or close the runner group there to public repositories. GitHub is asked again each hour, and as the controller starts. If strangers may run code on this machine, write [`unsafePublicRepositories: true`](configuration.md#targets) in the entry |
| `scale_set_refused` | Correct what the message says: GitHub did not make the scale set, or made it with other labels |
| `scale_set_orphaned` | Give the configuration a credential that reaches the address, and restart the controller. With none, Runpool gives the scale set up after about two weeks, and it stays at GitHub until a person deletes it |
| `github_failing` | See whether the machine reaches GitHub, and [the status of GitHub](https://www.githubstatus.com) |
| `session_down` | The same. When the message says `another session has the scale set`, look for another controller, as one with [a copy of the state](#copy-and-restore) |

### The runners

| Code | What to do |
| --- | --- |
| `start_failing` | Correct what the log says. For a scale set the message says when the next runner is tried. An image is tried again after a day, and the one before it serves until then |
| `runner_failing` | Correct what the message says: runners start and take no job |
| `runner_stuck` | See in the log what Docker answers. A runner that is over, is past its time or did not finish its start is still on the machine, and keeps its room |
| `gateway_failed` | When the message says that the job goes on with no network, cancel it at GitHub and run it again. Before that the controller goes on trying to give its gateway the networks of the machine |

### The images

| Code | What to do |
| --- | --- |
| `image_missing` | Check the name of the image, its registry and the credential. Its jobs wait |
| `registry_failing` | Check the registry and the credential. Jobs go on in the image that is here |
| `image_pending` | See with `docker image ls --digests` whether the image is here. Its check waits for room behind the jobs |
| `image_refused` | Build the image with what it lacks, or name another one |
| `image_unchecked` | Correct on the machine what the message says |
| `profile_invalid` | Correct the files and variables of the profiles and restart the controller, or correct the new image. The former one goes on |
| `runner_eol_soon`, `runner_eol` | Update Runpool, or name an image with a newer runner |

## The state

The state is the folder `/var/lib/runpool/state` of the container, on the volume `runpool-state`. It
says which runners, scale sets and images are of this instance. It holds no secret.

| File | What it is |
| --- | --- |
| `state.db` | The state, in SQLite |
| `state.db-wal`, `state.db-shm` | The last changes, which may not be in `state.db` yet, and their index |
| `before-form-N.db` | The copy from before the last [update](#update) that changed the form |
| `runpool.lock` | Keeps a second controller out of the folder |

### Copy and restore

**Never copy the state while its controller runs.** The last changes are in `state.db-wal`, and SQLite moves them into
`state.db` as it works. A file that `cp` takes meanwhile may be old, or have half of a change. Stop the controller,
copy the whole folder, and start it again. The jobs go on.

```bash
docker compose down &&
docker run --rm -v runpool_runpool-state:/state:ro -v "$PWD":/copy busybox sh -c \
  'ls /state/state.db && tar -C /state -cf /copy/runpool-state-$(date +%Y%m%d-%H%M%S).tar .'
docker compose up -d
```

Each copy has the moment in its name, so none is written over another. To restore one, put its name after `COPY=`:

```bash
docker compose down &&
docker run --rm -v runpool_runpool-state:/state -v "$PWD":/copy:ro -e COPY=runpool-state-DATE.tar busybox sh -c \
  'tar -xOf "/copy/$COPY" > /dev/null && rm -rf /state/* && tar -C /state -xf "/copy/$COPY"' &&
docker compose up -d
```

The first `tar` reads the whole copy, so that nothing is deleted for one that is not there or is cut. When a step
fails, the controller stays stopped: unless it was that first `tar`, restore again before you start it, since it makes
a new instance on an empty state. What the state recorded since the copy is lost:

- A job ends when its runner was made after the copy: the controller removes each container of its
  instance that its state does not know.
- A scale set that was made after the copy serves on when it is as the configuration asks.
  Otherwise it stays at GitHub.
- The history does not have the jobs that ended after the copy.

**A state belongs to one machine and one controller.** A copy has the same instance. On the same machine the second
controller refuses to start, and `docker ps --filter label=io.runpool.controller=true` lists both. On another machine
nothing refuses it: both ask GitHub for the same scale sets, and GitHub gives the session of each to one of them.
Install a second machine with a volume of its own.

`docker volume prune --all` deletes each volume that no container uses: the cache volumes between jobs, and the
state while the container of the controller is removed. Leave it out of what cleans the machine.

### A state that does not open

The controller reads every page of the state when it starts, and never repairs one.

| The log says | What to do |
| --- | --- |
| `the state is damaged` | [Copy the whole folder](#copy-and-restore) before anything else, and use `docker compose down`. Then restore an older copy, or [uninstall](#uninstall) with `--scale-sets keep`. When there is no older copy and `uninstall` cannot open the state either, remove by hand the containers, and then the networks and volumes, of that instance, which ends its jobs: `docker ps --all`, `docker network ls` and `docker volume ls` list those of every instance with `--filter label=io.runpool.instance`. After an uninstall or a removal by hand, and never after a restore, `docker compose down --volumes` empties the state for a new instance |
| `this is not a state of Runpool, or its beginning is damaged` | When Runpool worked in this folder, copy it whole and restore an older copy, or with none go on as in the row above. Otherwise give Runpool a folder of its own |
| `a newer version of Runpool wrote this state` | Start that version, or [go back](#go-back) |
| `there is no state here, but there is a copy of a former one`, or `the log of one` | `state.db` was deleted or moved. Put it back, or follow what the message says. To copy the folder here, use [the command for it](#copy-and-restore) without `ls /state/state.db &&` |
| `another program of this machine has the name of this instance` | Another controller has a copy of this state, an `uninstall` is at work, or the former controller has not ended yet. `sudo ss -xlp` names the program. Stop the one that should not be there |

## Disk

Every 30 seconds the controller measures the disk of the images and that of the volumes and the
state, which may be the same one.

| | No new job begins | Jobs begin again |
| --- | --- | --- |
| Free bytes | Under `reserve.freeDisk` | With a twentieth more, at most 1 GiB, or after 10 minutes over the reserve |
| Free inodes | Under 100,000, or a tenth of a disk with less than a million | With a twentieth more, or after 10 minutes over the limit |

The jobs that run go on and may fill what is left, so choose a reserve that is larger than what they write. When a job
ends its files go. A [cache volume](configuration.md#cachevolumes) stays, and `status --json` lists each one.
`docker system df` shows what else is there. Runpool removes by itself an image that it pulled and that no profile
needs any more, unless somebody gave it another name.

**A disk that is full when the controller starts** has no room for the state. The controller then
removes the runners of its instance that do not run, and writes in the log how each one ended, since
the history will not have it. It removes no runner that works and no cache. When that is not enough
it ends, and tries again each time Docker starts it: make room on the disk.

## The network of the machine

The controller uses the network of its machine (`network_mode: host`), to see which networks a job
must not reach. Leave that line as it is. On a platform that manages the Compose file, give the
service no domain and no network. A Swarm stack does not take `network_mode`.

- **It needs no open port.** The controller calls GitHub. Only the check of the machine listens, for
  some minutes, on a port of every address. It answers nothing, and closes with the check.
- **The private networks are closed to the jobs, and so is each network that the machine names:** its
  addresses, its routes and rules, and the networks of Docker. The configuration
  [opens some](configuration.md#private-addresses).
- **A change reaches the jobs that run,** in about a second, or in a minute when the kernel or
  Docker did not tell of it.
- **A network of public addresses that the machine does not name is open to every job:** one that
  only its router knows, or one behind a VPN that takes all the traffic, or behind IPsec, and has no
  route of its own. Name it in [`network.denyCIDRs`](configuration.md#network).

The [threat model](threat-model.md) says what this protects and what it does not.

## Uninstall

First see what the instance has. This changes nothing, and says the id of the instance:

```bash
docker compose exec runpool /runpool uninstall
```

Then stop the controller, remove the instance by that id, and remove the container and the volume:

```bash
docker compose down &&
docker compose run --rm runpool uninstall --confirm b7f3c1d2 --scale-sets delete &&
docker compose down --volumes
```

Never use the last command before the one above it says that the instance is removed: until then the volume alone knows
what is left. Use `down` here, and not `stop`: a stopped container starts again with Docker, and makes a new instance
on the empty state.

| Option | What it does |
| --- | --- |
| `--confirm ID` | Removes the instance of that id. Any other id is refused. It needs one of the two `--scale-sets` beside it |
| `--scale-sets delete` | Deletes its scale sets at GitHub, by the credentials of the configuration |
| `--scale-sets keep` | Leaves them there, for whoever has lost the credentials. Nobody serves their jobs any more. GitHub is not told, so a job that it gives to a waiting runner just as that one is removed ends with it |
| `--stop-jobs` | Ends the jobs that run |

Everything is checked before anything goes: that all was read, that GitHub answers about each scale
set, and that no runner has a job. While a runner waits for a job, the check takes more than a
minute. When something fails here, the message says `Nothing was touched`.

Then the runners, containers, networks, volumes, scale sets and images go, and the state last. An
image stays that was here before Runpool, that has another name, or that something else uses. When a
step fails or the command is killed, use the same command again: it goes on from there.

- **With a damaged state** only `--scale-sets keep` works, while the state still says its instance. A
  scale set that the state has lost has the id of the instance in its name at GitHub.
- **With a full disk** the command is refused. Start the controller, which [makes room](#disk), stop
  it, and use the command again.
- The configuration, the secrets and the image of Runpool stay. Remove them by hand.

## What a version number promises

Versions are `MAJOR.MINOR.PATCH`, by [Semantic Versioning](https://semver.org). A change that breaks
any of these raises the first number:

| What | What stays |
| --- | --- |
| Commands | Their names, options and exit codes |
| Configuration | A file goes on working, and [means the same](configuration.md#how-the-file-grows) |
| `status --json` | [The fields](status-api.md#what-changes-the-version) of `schemaVersion: 3` and what they mean |
| Codes of attention | What each one means |
| State | Each release of version 2 opens the state of an earlier one of version 2, and moves it forward. The way back is the copy |

These may change in any version: the words of messages, of the log and of the page of `status`; the form of the state;
and the names and labels of the containers, networks and volumes that Runpool makes.

To come from an earlier major version, see [Upgrade from 1.x](upgrade-from-1.x.md).
