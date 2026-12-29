# Status document

`runpool status --json` prints how an instance is, as one JSON document for programs. This page describes
version 3 of it, and the two options that answer with an exit code: `--check` and `--alive`.

The schema is [`status-v3.schema.json`](status-v3.schema.json). `runpool status` with no option prints the same
facts as a page for a person, whose words and form may change at any time. There is no port and no file of metrics:
[one document says how an instance is](adr/2026-12-28-one-document-says-how-an-instance-is.md).

## Example

Run it in the container of the controller, whose name `docker ps --filter label=io.runpool.controller=true` prints:

```sh
docker exec CONTAINER /runpool status --json > status.json
jq -r '.controller, .host.admission.state, (.attention | length)' status.json
```

```text
running
open
0
```

This is the whole document of a machine with one profile, one job that runs and one that is over, on fewer lines:

```json
{
  "schemaVersion": 3, "version": "v2.0.0", "instance": "b7f3c1d2",
  "takenAt": "2026-12-29T09:30:00.286741Z",
  "controller": "running",
  "config": {"path": "/etc/runpool/config.yaml", "valid": true, "errors": [], "warnings": []},
  "attention": [],
  "host": {
    "engine": {"name": "docker", "version": "29.10.1", "supported": true, "floor": "29.10.1", "liveRestore": true},
    "isolation": {"mode": "none", "checkedAt": "2026-12-29T08:01:12.278Z", "failures": [], "unheard": []},
    "nanoCPUs": {"total": 8000000000, "reserved": 1000000000, "used": 2000000000},
    "memoryBytes": {"total": 34359738368, "reserved": 2147483648, "used": 4294967296},
    "swapBytes": {"total": 0, "reserved": 0, "used": 0},
    "disks": {
      "measuredAt": "2026-12-29T09:29:41.52Z", "error": null,
      "fileSystems": [{"holds": ["images", "volumes", "state"], "freeBytes": 227633266688}]
    },
    "admission": {"state": "open", "code": null, "message": null, "changedAt": "2026-12-29T08:01:12.301Z"}
  },
  "runnerImages": [{
    "reference": "ghcr.io/acme/runner:1",
    "digest": "sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
    "profiles": ["runpool-standard"], "state": "current", "error": null,
    "runnerVersion": "2.339.1", "runnerEOLAt": "2027-02-27T00:00:00Z", "runnerEOLSource": "github"
  }],
  "scaleSets": [{
    "id": 1, "githubID": 12, "name": "runpool-standard.x64.b7f3c1d2-1",
    "url": "https://github.com/acme/app", "runnerGroup": "Default", "profile": "runpool-standard",
    "labels": [
      {"name": "runpool-standard", "lastRequestedAt": "2026-12-29T09:20:03Z"},
      {"name": "docker", "lastRequestedAt": null}
    ],
    "state": "serving", "error": null, "lastContactAt": "2026-12-29T09:29:22.907Z",
    "assignedJobs": 1, "runners": 1, "fitsNow": 2
  }],
  "unservedTargets": [],
  "runners": [{
    "name": "runpool-standard-b7f3-148kr12d", "purpose": "job",
    "scaleSetID": 1, "url": "https://github.com/acme/app", "profile": "runpool-standard", "state": "registered",
    "job": {"repository": "acme/app", "name": "test", "runID": 16273849502, "labels": ["runpool-standard"], "result": null},
    "createdAt": "2026-12-29T09:20:04.118Z", "firstBusyAt": "2026-12-29T09:20:19.64Z", "finishedAt": null,
    "exitCode": null, "stopReason": null
  }],
  "history": {"total": 1, "last": [{
    "name": "runpool-standard-b7f3-043gkj0z", "purpose": "job",
    "scaleSetID": 1, "url": "https://github.com/acme/app", "profile": "runpool-standard", "state": "removed",
    "job": {"repository": "acme/app", "name": "test", "runID": 16273849501, "labels": ["runpool-standard"], "result": "succeeded"},
    "createdAt": "2026-12-29T08:50:02.114Z", "firstBusyAt": "2026-12-29T08:50:17.803Z", "finishedAt": "2026-12-29T08:57:31.25Z",
    "exitCode": 0, "stopReason": null
  }]},
  "cacheVolumes": [{
    "name": "runpool-cache-b7f3c1d2-s7dpnnqre3sjqdeh", "url": "https://github.com/acme/app",
    "runner": "runpool-standard-b7f3-148kr12d", "lastUsedAt": "2026-12-29T09:20:04.131Z", "retiring": false
  }],
  "loops": [
    {"name": "sessions", "lastHeartbeatAt": "2026-12-29T09:29:22.915Z", "error": null},
    {"name": "count", "lastHeartbeatAt": "2026-12-29T09:29:33.402Z", "error": null},
    {"name": "disk", "lastHeartbeatAt": "2026-12-29T09:29:11.509Z", "error": null},
    {"name": "network", "lastHeartbeatAt": "2026-12-29T09:29:38.77Z", "error": null},
    {"name": "runner", "lastHeartbeatAt": "2026-12-29T09:29:05.246Z", "error": null}
  ]
}
```

## How to read it

- **Check `schemaVersion` first.** Stop at a number that your program does not know.
- **Pass over what you do not know.** Version 3 may gain fields and words, as the next section says.
- **Every field of the schema is there.** What is not known, or is not there, is `null`, and never 0, an empty
  text or `false`. A list is never `null`: it is empty.
- **Read `controller` before the rest.** The document comes from the state and the configuration, and asks neither
  the container engine nor GitHub. Unless a controller runs, all that one writes is as the last one left it, and for
  some minutes after a start a part of it still is.
- **`config` is the file that [the container has now](configuration.md#what-takes-effect-when).** The controller may go
  on by an older one, read when it started. `reserved`, the `profiles` of an image and `fitsNow` are by that of now too.
- **Go by codes and states, and not by a `message`,** whose words may change at any time.
- **A moment is in UTC, in the form of RFC 3339.** It may have a fraction of a second or none.
- **A size is in bytes, and processors are in billionths of one:** 1500000000 is one and a half.
- **A character that a terminal would obey is written as `\u` and its number.** Some texts come from a workflow, such
  as the name of a job. Of a long text the state keeps the first 1,024 bytes.

## What changes the version

| Change | Version |
| --- | --- |
| A new field | 3 |
| A new word where the schema does not list them all: a `code`, a `stopReason`, an isolation `mode`, the name of a loop | 3 |
| A field that leaves, or whose meaning changes | 4 |
| A new word where the schema lists them all, as for each `state`, `controller` and `purpose` | 4 |

## Fields

| Field | Type | Meaning |
| --- | --- | --- |
| `schemaVersion` | number | 3 |
| `version` | string | The version of the program that made the document, which may not be that of the controller |
| `instance` | string or null | The name of the instance. `null` when no controller ever began here |
| `takenAt` | moment | When the document was made |
| `controller` | string | `running`, `stopped` or `never_started` |
| [`config`](#config) | object | Whether a controller would start with the configuration |
| [`attention`](#attention-codes) | array | Each thing that needs a person. Empty when nothing does |
| [`host`](#host) | object or null | The machine. `null` with `never_started` |
| [`runnerImages`](#runnerimages) | array | The images that jobs run in, will run in or ran in |
| [`scaleSets`](#scalesets-and-unservedtargets) | array | The scale sets of this instance |
| [`unservedTargets`](#scalesets-and-unservedtargets) | array | The addresses of the configuration that have no scale set |
| [`runners`](#runners-and-history) | array | The runners that are not over, the oldest first |
| [`history`](#runners-and-history) | object | The runners that are over and had a job |
| [`cacheVolumes`](#cachevolumes) | array | The cache volumes |
| [`loops`](#loops) | array | The signs of life of the controller |

With `never_started` there is no state yet: only `config` and `attention` say something, and every other list is empty.

An `error` is `null` or an object with `code`, `message` and `since`, there as soon as the controller finds it. Once it
needs a person `attention` tells of it, mostly by the same [code](#attention-codes): one `profile_invalid` is told as
`config_invalid` of the profile when no other image of its name serves. That of `disks` and of a loop has no `code`.

### config

| Field | Meaning |
| --- | --- |
| `path` | The file that was read: `/etc/runpool/config.yaml`, or that of `--config` |
| `valid` | Whether a controller would start with it |
| `errors` | Why none would, one text for each problem, with its line and column when it has them. After a hundred, the last text says how many more there are |
| `warnings` | What a person has to know of a valid file. It is not in `attention` |

A valid file may have a profile that gets no job, because one of its files is wrong or the machine is too small for it.
That is in `attention`, as `config_invalid`.

### host

| Field | Meaning |
| --- | --- |
| `engine` | `name`, `version`, `supported`, `floor` (the oldest supported version) and `liveRestore` (whether jobs go on when the engine starts again). `null` until a controller has seen it. An engine that is not supported is not in `attention` |
| `isolation` | The last check of whether the machine keeps a job in: `mode`, `checkedAt`, `failures` (what did not hold, such as `jobs_hear_no_other`; no job begins while there is any) and `unheard` (the ways by which the machine hears no container, such as `udp over IPv6`, so the check proved nothing of them). `null` until there was one |
| `nanoCPUs`, `memoryBytes`, `swapBytes` | `total` of the machine, `reserved` for what is no job, and `used` by the runners on the machine. `total` is `null` until a controller has read it, and that of the swap also when it cannot be read. `reserved` is `null` while `config.valid` is `false` |
| `disks` | `measuredAt`, which is `null` until they were measured, `error` (why the measures after that one fail) and `fileSystems`, each with what it `holds` (`images`, `volumes`, `state`) and its `freeBytes` |
| `admission` | Whether a new runner may start: `state`, `code`, `message` and `changedAt` |

`admission.state` is `open`, `closed`, or `unknown` while nothing has judged it, when no runner may start either. The
jobs that run go on in any case. When it is closed, `code` is `disk_low`, `disk_unmeasured`, `networks_unread`,
`isolation_failed` or `isolation_unchecked`, or one of two that are no fault: `starting` and `stopping`.

### runnerImages

| Field | Meaning |
| --- | --- |
| `reference`, `digest` | The name that the image is asked for by, and the digest that the name had. The image of a profile that names none has no tag in its `reference` |
| `profiles` | The profiles of the configuration whose jobs run in it. Empty while `config.valid` is `false` |
| `state` | See below |
| `error` | What is wrong with it, or `null` |
| `runnerVersion` | The version of the GitHub runner in it. `null` until it is known |
| `runnerEOLAt` | When GitHub stops giving jobs to that version. `null` when there is no date |
| `runnerEOLSource` | Who says so: `github`, or `runpool`, which reckons the date while GitHub does not answer. `null` until somebody was asked |

| `state` | Meaning |
| --- | --- |
| `candidate` | It waits for its pull, its check or its turn, and no job starts in it |
| `current` | New jobs start in it |
| `previous` | The way back, until the current one has finished a job |
| `failed` | Its check or its starts failed. It may be tried again |
| `retiring` | No job starts in it any more, and the engine may still have it |

### scaleSets and unservedTargets

There is one scale set for each address, runner group and profile, and for some time the one that it replaces.

| Field | Meaning |
| --- | --- |
| `id` | The number that Runpool gives it. No other one of this instance ever has it. Tell two of one address, runner group and profile apart by it: the one that is replaced stays until GitHub has it no more |
| `githubID` | The number that GitHub gives it. `null` until it did |
| `name`, `url`, `profile` | Its name at GitHub, its address and its profile |
| `runnerGroup` | Its runner group, or `null` when GitHub gives no name |
| `labels` | What jobs ask for it by, the name of the profile first: `name` and `lastRequestedAt`, which is `null` when no job is known to have asked |
| `state` | `creating`, when GitHub may have it already; `serving`, when GitHub has it; `failed`, when it takes no jobs because of its `error` and is tried again; or `retiring`, when nobody wants it and GitHub may still have it |
| `error` | What is wrong with it, or `null`. One that serves may have an error too, and with `public_repository` it gets no new jobs |
| `lastContactAt` | When GitHub last answered in its session |
| `assignedJobs` | How many jobs GitHub last said that it has, with those that run. `null` before the first count |
| `runners` | How many of its runners are on the machine |
| `fitsNow` | How many more of its runners the machine has room for. 0 when none can ever start here. It says nothing of `host.admission`. `null` while `config.valid` is `false`, when the file has no such profile, or before a controller has seen the engine |

An unserved target has the `url` of an address, the `runnerGroup` that the configuration names or `null`, and always an
`error`, with the code `credential_refused`, `runner_group_missing`, `public_repository` or `github_failing`.

### runners and history

`history.last` has the last 50 runners that are over and had a job, the newest first, and `history.total` how many the
state still has. It forgets each one after `history.maxAge` of the configuration. Both lists have the same fields:

| Field | Meaning |
| --- | --- |
| `name` | Its name, at GitHub too |
| `purpose` | `job`, or `probe` for one that only tries whether jobs work here, of which GitHub never hears |
| `scaleSetID`, `url` | The `id` and the address of its scale set, which may be in `scaleSets` no more. `null` for a probe of none |
| `profile` | Its profile |
| `state` | `creating`, `provisioned` (its containers are there, and GitHub may know it), `registered` (GitHub knows it, and it may take a job or has one), `finished` (it may still be on the machine) or `removed` (nothing of it is on the machine) |
| `job` | `repository` with its owner, `name`, `runID`, `labels` that the job asked for, and `result` in the words of GitHub, such as `succeeded`, `failed` or `canceled`. `null` until GitHub names a job |
| `createdAt`, `finishedAt` | When it was created, and when it finished |
| `firstBusyAt` | When it first said that it has a job. GitHub may name the `job` before that, or never |
| `exitCode` | That of the runner, and not of its job. `null` when it is not known |
| `stopReason` | Why Runpool stopped it, or `null` when it did not or nobody knows |

A `removed` runner stays in `runners` while GitHub may still have it or count its job.

| `stopReason` | Meaning |
| --- | --- |
| `job_timeout` | It had lived for `jobTimeout` of its profile |
| `job_completed` | GitHub said that its job was completed, and the runner still went on 10 minutes later |
| `scaled_down` | It had no job and was not needed |

### cacheVolumes

`name` is that of the volume in the container engine, and `url` the repository whose jobs have it. `runner` is the name
of the runner that has it now, or `null` while it is free. `lastUsedAt` is when a runner last took it or gave it back.
With `retiring` no runner is given it any more, and it waits to be removed.

### loops

Each part of the controller that has to go on writes a sign of life when a pass of its work ends: `name`,
`lastHeartbeatAt`, which is `null` when it never gave one, and `error`, with what failed in the last pass and stands
nowhere else in the document. A sign may be almost 4 minutes old while all goes well.

| `name` | What it looks after |
| --- | --- |
| `sessions` | The scale sets and their sessions at GitHub |
| `count` | How many runners there are and should be, and those that were left over |
| `disk` | The free room of the disks |
| `network` | The networks of the machine, which are closed to jobs |
| `runner` | The images of the runners |

## Exit codes

| Option | 0 | 1 |
| --- | --- | --- |
| `--json` | It printed the document, whatever that says | It could not read, and printed no document |
| `--check` | Nothing needs a person, and it printed nothing | Something does, and the standard output has one line for each. Or it could not read, and the standard output is empty |
| `--alive` | The controller gives signs of life | It does not, or the state could not be read |

A command that is written wrongly ends with 2, as with two of these options at once. Whenever it could not do what was
asked, the reason is on the standard error. It cannot read a state that is damaged, that a newer version wrote, or that
an older one wrote and no controller of this version has opened yet. `--json` and `--check` look for damage in the
whole state, and `--alive` only in what it reads. It gives up on a disk that does not answer: `--alive` after at most 5
seconds, the others after at most 30, and each may need 5 more to end.

`--json` and `--check` have to run on the network of the machine, as the controller does. From any other one they take
the controller for stopped.

`docker exec` needs a container that runs. In one that does not, it fails by itself with 1, and nothing is on the
standard output. While the controller is stopped, ask in [another container of the same service](operations.md#commands),
which has the same mounts and network: `docker compose run --rm -T runpool status --json`.

## --check

It judges by the list `attention` and by nothing else, so it and `--json` cannot disagree. Each line is the code, what
it is about, the message and since when. What is `null` in the document is left out.

```text
disk_low: the disk of the images and the volumes and the state (/ and /var/lib/runpool/state in the controller) has 12.4GiB free of 100GiB: no job starts under 20GiB, which is reserve.freeDisk, and jobs start again with 21GiB, or after 10 minutes over 20GiB, since 2026-12-29T09:12:40Z
runner_group_missing: https://github.com/acme (runner group builders): there is no runner group "builders", since 2026-12-29T08:01:09Z
```

While the controller starts again, for some seconds, the answer is `controller_stopped`. A program that asks each minute
passes over that when it waits for the same answer twice in a row.

## --alive

It is for the health check of the container, and for whatever starts the controller again: Docker by itself only marks
the container as `unhealthy`. `--alive` reads the signs of life in the state and nothing else. So it does not fail for
what a new start does not mend, such as a refused credential, or a file that was made wrong while the controller runs.

- A loop has stopped when another one gave a sign 4 minutes after its last, and all have when none gave a sign for 4
  minutes. The standard error names them.
- After the first start, or a start that follows 4 minutes with no controller, it ends with 1 until each loop has passed
  once. A health check needs a start period of some minutes for that.
- For up to 4 minutes after a controller has ended it still ends with 0. Whoever runs the container sees that end.

## Attention codes

Each entry of `attention` has `code`, `about`, `message` and `since`. No two entries of a document have the same `code`
and `about`, so the two together name a thing for as long as it goes on. `since` is `null` when the state does not say.

A thing that may end by itself is told only after the time in the table, for the reasons in
[what needs a person is judged from the state](adr/2026-12-28-what-needs-a-person-is-judged-from-the-state.md). After a
start of the controller, or once the machine has slept for 4 minutes:

- What is wrong with an address, a scale set, an image or a runner is told once each loop has passed, or after 4
  minutes.
- The times of the table begin again. Those of `starting`, `isolation_unchecked` and `image_pending` go on when the
  controllers before ended one after the other and none could say whether the machine takes jobs.
- What was wrong with an image before is told after 10 minutes, and so is a failed isolation until the machine was
  checked anew.

`runpool status` says what to do about each code, and so does [Operations](operations.md#codes-of-attention).

| `code` | `about` | Told | Meaning |
| --- | --- | --- | --- |
| `controller_stopped` | `null` | at once | No controller of this instance runs, or this command is not on the network of the machine |
| `store_failing` | `null` | after 4 minutes | A controller seems to run, and no loop has given a sign. The state refuses changes, as on a full disk, or another program has the name of the instance: the controller of a copy of the state, or a command such as `uninstall` |
| `loop_stopped` | loop | after 4 minutes | This loop gives no sign of life, and others do |
| `loop_failing` | loop | after 11 minutes | This loop goes on, and its passes fail |
| `starting` | `null` | after 10 minutes | No job begins, since the controller has not been able to say whether the machine may take one. It is not told while the first check of the machine waits for an image or for room |
| `disk_low` | `null` or image | at once, or after 10 minutes for an image | A disk has too little free room or too few inodes, and no job begins. With an image: its pulls made the disk low, so it is not pulled for now |
| `disk_unmeasured` | `null` | at once | The free room of a disk cannot be measured, and no job begins |
| `networks_unread` | `null` | at once | The networks of the machine cannot be read, and no job begins |
| `isolation_failed` | `null` | at once | The last check found that the machine does not keep a job in, and no job begins |
| `isolation_unchecked` | `null` | after 10 minutes | Nobody could check whether the machine keeps a job in, and no job begins |
| `config_invalid` | file or profile | at once | The file: no controller would start with it. The profile: it gets no job, because of its size, its files, its variables or its image |
| `credential_refused` | address | at once | The credential cannot be used, or GitHub refuses it there, or says that there is no such address |
| `runner_group_missing` | address and runner group | at once | GitHub has no such runner group there |
| `public_repository` | address, or address and runner group | at once | The repository is public, or the runner group lets public repositories in, and the entry does not accept it. It gets no new jobs |
| `scale_set_refused` | scale set | at once | GitHub refused to make the scale set, or made it otherwise than asked |
| `scale_set_orphaned` | scale set | at once | The scale set has to go, and no credential of the configuration reaches it |
| `github_failing` | address | after 10 minutes | GitHub does not answer for this address, answers with an error or asks to wait |
| `session_down` | address | after 10 minutes | The session of a scale set fails or gets no answer, so its jobs wait or come late |
| `start_failing` | scale set or image | after 3 starts and 4 minutes, or at once for an image | The runners of the scale set do not start. With an image: they did not start in it, and the one before it is in force again |
| `runner_failing` | scale set | after 15 minutes | Its runners start and take no job |
| `runner_stuck` | `null` | after 10 minutes | Runners that should have left the machine are still on it, and keep their room |
| `gateway_failed` | runner | at once, or after 10 minutes | At once: the gateway of the runner is gone, and its job goes on with no network. After 10 minutes: the gateway does not take the networks that the machine has now |
| `image_pending` | image | after 30 minutes | The only image of this name is still being pulled or checked |
| `image_missing` | image | after 10 minutes | The machine does not have the image and cannot get it, and no other one of this name serves |
| `image_refused` | image | at once | The image lacks something that every job needs |
| `image_unchecked` | image | after 10 minutes | Nobody could say whether jobs work in the image, for a reason that is not the image |
| `profile_invalid` | image | at once | No job of its profiles works in this image, and another one of the same name stays in force |
| `registry_failing` | registry | after 10 minutes | The registry does not say whether there is a newer image, or does not give it. The one that the machine has goes on |
| `runner_eol_soon` | image | 7 days before | GitHub will give no more jobs to the runner in the image, and no newer one is on its way |
| `runner_eol` | image | at that moment | GitHub gives no more jobs to the runner in the image |

An address is its URL. A scale set is its name, `at` and its URL. A runner group stands in parentheses after the URL.

While no controller runs, `controller_stopped` stands for what is told of the loops, for each reason why the machine
takes no jobs, and for `session_down`, `runner_failing`, `runner_stuck` and the `start_failing` of a scale set. The rest
is told as the last controller left it.

## Examples with jq

Each one reads the file `status.json` of the first example. Stop at a version that the program does not know, by the
exit code of `jq -e`, which is 1 when the answer is `false`:

```sh
jq -e '.schemaVersion == 3' status.json
```

One line for each thing that needs a person:

```sh
jq -r '.attention[] | [.code, .about // "-", .message] | @tsv' status.json
```

What is free for more jobs, or `null` when it is not known, and nothing at all with `never_started`:

```sh
jq 'def free: if .total == null or .reserved == null then null else [.total - .reserved - .used, 0] | max end;
  .host | values | {nanoCPUs: (.nanoCPUs | free), memoryBytes: (.memoryBytes | free)}' status.json
```

The jobs that run now:

```sh
jq -r '.runners[] | select(.state == "registered" and .firstBusyAt != null)
  | "\(.firstBusyAt) \(.profile) \(.job.repository // "?") \(.job.name // "?")"' status.json
```

How many seconds each of the last jobs took. `fromdateiso8601` takes no fraction of a second, so it is cut first:

```sh
jq -r 'def seconds: sub("\\.[0-9]+"; "") | fromdateiso8601;
  .history.last[] | select(.firstBusyAt != null and .finishedAt != null)
  | "\((.finishedAt | seconds) - (.firstBusyAt | seconds)) \(.job.result // "?") \(.job.name // "?")"' status.json
```

The labels that no job is known to have asked for:

```sh
jq -r '.scaleSets[] | .name as $set | .labels[] | select(.lastRequestedAt == null) | "\($set) \(.name)"' status.json
```
