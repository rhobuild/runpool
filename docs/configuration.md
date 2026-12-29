# Configuration

Runpool reads one YAML file, `/etc/runpool/config.yaml`, which on the machine is [`config.yaml` beside
`compose.yaml`](install.md#the-files). The flag `--config` names another one. No variable sets a field.

The file says which machines a job can ask for (`profiles`), who may ask for them (`targets`), by which
secrets (`credentials`), and what of this machine no job gets (`reserve`). `runpool migrate` writes one from
a file of 1.x: [Upgrade from 1.x](upgrade-from-1.x.md) has the steps.

## A file that works

```yaml
apiVersion: runpool.rhobuild.com/v2
isolation: none
reserve:
  cpu: 1
  memory: 2GiB
  freeDisk: 20GiB
profiles:
  - name: runpool-standard
    cpu: 1.5
    memory: 6GiB
targets:
  - urls: [https://github.com/example-person/website]
    credential: github
    profiles: [runpool-standard]
credentials:
  - name: github
    githubTokenFile: /run/secrets/runpool/token
```

With it a job of that repository gets 1.5 processors and 6 GiB, [its gateway included](#profiles), by this line:

```yaml
runs-on: runpool-standard
```

[A second example](../internal/config/testdata/everything.yaml) has every field: an organization
with two runner groups, a proxy, an image of its own and cache volumes.

## Check a file

```sh
docker compose run --rm runpool doctor --config-only
```

In [a container like that of the controller](operations.md#commands) it judges the file and, once that has no
error, the files for the jobs and those of the credentials, as they are now. It asks nothing of Docker, GitHub
or a registry.

A file with an error is refused whole, and `serve` does not start. The errors are told together, up to a
hundred, each with its line, its column and its field. A text that is not YAML, or another `apiVersion`,
hides the others. The file above, with `memory: 512MiB` and an address that begins with `http://`, gives:

```text
bad            the configuration: /etc/runpool/config.yaml:10:13: profiles[0].memory: it has to be 640MiB at least, for the job and its gateway together
               /etc/runpool/config.yaml:12:12: targets[0].urls[0]: its scheme has to be https
```

Such an error repeats nothing of the file but a range of addresses, since any other text may be a secret
in the wrong place. A `?` in it stands for a name that is no field, as that of a variable: go by the line
and the column. Some values are accepted with a warning, which `serve` logs, and `doctor` and `status` tell.

## How values are written

| Type | Form | Accepted | Refused |
| --- | --- | --- | --- |
| size | A whole number and `B`, `KiB`, `MiB`, `GiB` or `TiB`, up to `1024TiB` | `4GiB`, `512MiB` | `4G`, `4Gi`, `1.5GiB`, `4096` |
| processors | A number, with up to nine decimals, up to `1000000` | `2`, `0.5` | `500m`, `.5` |
| time | Whole numbers of `h`, `m` and `s`, in this order, up to `87600h` | `90m`, `1h30m`, `0s` | `1d`, `1.5h`, `0` |
| whole number | Digits | `1024` | `1e3`, `1_024` |
| boolean | `true` or `false` | `true` | `yes`, `True` |
| range | IPv4 in CIDR form, from its first address on. Never `/0` | `10.0.5.0/24`, `10.0.5.10/32` | `10.0.5.10/24`, `10.0.5.10` |
| word | Letters `a` to `z` in either case, digits, `.`, `_` and `-`, up to 64 characters. It begins with a letter or a digit | `runpool-standard`, `node.24` | `cpu=6`, `-large` |

No number has a sign, and none begins with `0` and another digit: `010` is refused. A zero means zero,
and never "the default" or "no limit". Quotes change nothing: `cpu: "2"` is `cpu: 2`.

The file is plain YAML: one document in UTF-8, of at most 1 MiB and 20,000 values. These are refused:

- a field that does not exist, and a key that stands twice;
- a field with nothing written, `null` or `""`: leave the field out. Only a variable of `env` may be
  `""`;
- anchors, aliases, merge keys and tags;
- a text with a line break, a tab or a character that nobody sees.

## Fields

`none` in a column of defaults means that the field may be left out, and that nothing stands in its place.

### Top level

| Field | Type | Default | What it does |
| --- | --- | --- | --- |
| `apiVersion` | text | required | `runpool.rhobuild.com/v2` |
| `isolation` | text | required | The wall between a job and this machine. `none` is the only value: a job is as strong as root on this machine, so serve only repositories that you trust with it |
| `reserve` | mapping | required | [What jobs never get](#reserve) |
| `everyProfile` | mapping | none | [What every profile has beside its own](#everyprofile) |
| `profiles` | list, one or more | required | [The machines that a job can ask for](#profiles) |
| `targets` | list, one or more | required | [Who may ask, and for which profiles](#targets) |
| `credentials` | list, one or more | required | [What opens GitHub and the registries](#credentials) |
| `cacheVolumes` | mapping | see its fields | [The limits of the cache volumes](#cachevolumes) |
| `history` | mapping | see its fields | [How long records are kept](#history-and-log) |
| `log` | mapping | see its fields | [What is logged](#history-and-log) |
| `network` | mapping | see its fields | [What no job reaches](#network) |

### `reserve`

| Field | Type | Default | What it does |
| --- | --- | --- | --- |
| `reserve.cpu` | processors | required | Processors that jobs never get |
| `reserve.memory` | size | required | Memory that jobs never get |
| `reserve.swap` | size | `0B` | Swap that jobs never get |
| `reserve.freeDisk` | size | required | The free space under which no job starts, on each disk where jobs write |

No field says how many jobs run at once. The machine without its reserve is the room for jobs, and as many
run as fit in it by the size of their profiles. A profile that is larger than all of that room takes no
job, `status` says so, and the others serve. [Disk](operations.md#disk) says how much to leave free, when
jobs start again, and the limit of inodes.

### `profiles`

A profile is a size, an image and what a job finds inside.

| Field | Type | Default | What it does |
| --- | --- | --- | --- |
| `name` | word, up to 40 characters | required | The exact word of `runs-on`: it gets this profile and no other |
| `cpu` | processors, `1` or more | required | Processors of a job |
| `memory` | size, `640MiB` or more | required | Memory of a job |
| `swap` | size | `0B` | Swap of a job, beside its memory |
| `pids` | whole number, `384` to `4194304` | `1024` | The most processes and threads of a job |
| `jobTimeout` | time, `1m` to `120h` | `8h` | The longest life of a runner, from when it joins GitHub. Then Runpool stops it, whatever its job does |
| `image` | [image](#images) | GitHub's runner image | The image in which the job runs |
| `imageCredential` | name of a credential | none | The credential of the registry that has `image`. It has `registry`, and is refused without `image` |
| `labels` | list of words | none | [Words that are true of this profile](#names-and-labels). Others may have them too |
| `env` | mapping of texts | none | [Variables of the job](#variables) |
| `files` | mapping of texts | none | [Files of the job](#files) |
| `allowPrivateCIDRs` | list of ranges | none | [Private addresses that the job may reach](#private-addresses) |

`cpu`, `memory` and `pids` are for a job and its gateway together: [Size](workflows.md#size) says what the
gateway takes. Give `jobTimeout` more than the longest `timeout-minutes` of the workflows, so that
[GitHub ends a job that takes too long](workflows.md#time), and not Runpool.

### `everyProfile`

It has four fields of a profile and no other: `labels`, `env`, `files` and `allowPrivateCIDRs`. Every
profile has them beside its own.

- Labels and ranges add up. One that stands here and in a profile is refused as repeated.
- For a variable of one name, or a file of one place, the one of the profile wins.

### Names and labels

- A name and a label are compared without case. No word stands twice in a profile, and the name of a
  profile is no label anywhere in the file.
- A profile has at most 20 words: its name, its labels and those of `everyProfile`.
- A word that is false of this machine is refused: another system, such as `windows`, or another
  architecture, such as `arm64` on an x64 machine.
- A name is not a word that other runners have too, such as `linux`, `x64` or `self-hosted`. These may
  be labels, and `self-hosted` gets a warning.
- Where the profile is offered to github.com or a host of ghe.com, a label of GitHub's own machines,
  such as `ubuntu-latest`, is refused. Another word that begins with `ubuntu-`, `windows-`, `macos-`
  or `xcode-` gets a warning.

Runpool adds no label by itself: a job that asks for `linux` or `x64` needs the word in the file.
`everyProfile.labels` is the place for what is true of the whole machine.

Runpool compares the words of this file alone. When two machines serve one address, a name that both have
gets either, so let it mean the same on both, and let no name of one be a label of the other.

### Images

`image` is a name with a tag, as in `ghcr.io/example-company/ci-java:21`, with a digest, or with both. A
name alone is refused.

- **A tag is followed.** Runpool asks the registry for it at each start and each hour, and
  [what it has then runs as root on this machine](threat-model.md#images), with nobody asked.
- **A digest stays,** also beside a tag. It is `sha256:` and 64 digits from `0` to `f`.
- **With no `image`,** jobs run in `ghcr.io/actions/actions-runner`, by the digest that the release of
  Runpool was tested with.

A profile takes jobs once its image was tried with the variables and the files of the profile.
[An image of your own](workflows.md#an-image-of-your-own) says what it must have, and how a new one takes
the place of the one before.

### Variables

`env` gives variables to the runner and to the Docker of the job. They win over those of the image.

- A name has letters, digits and `_`, and begins with no digit. A name and its value have less than
  128 KiB together.
- These belong to GitHub's runner, to Runpool or to the Docker of the job, and are refused in either
  case: `GITHUB_*`, `RUNNER_*` but for `RUNNER_TOOL_CACHE`, `ACTIONS_RUNNER_INPUT_*`, `RUNPOOL_*`,
  `DOCKER_HOST`, `DOCKER_CONTEXT`, `DOCKER_CERT_PATH`, `DOCKER_TLS` and `DOCKER_TLS_VERIFY`.
- `PATH` takes the place of the one of the image, so it has to name the folders of that one too.

**Put no secret here.** Any job of the profile can print a variable. Secrets of a workflow belong in
GitHub, by repository or environment.

### Files

`files` puts files in the job. Each key is the whole path in the job, and each value is the name of a
file in [the folder `files`](#the-folder-files):

```yaml
everyProfile:
  env:
    NODE_EXTRA_CA_CERTS: /etc/ssl/certs/ca-certificates.crt
  files:
    /etc/ssl/certs/ca-certificates.crt: ca-certificates.crt
    /etc/docker/daemon.json: docker-daemon.json
    /home/runner/.docker/config.json: docker-client.json
```

- A file takes the place of the one that the image has there, and folders that lack are made. No
  folder on the way may be a link.
- Under the home of the user of the image, a file belongs to that user, with mode `0600`. Elsewhere it
  belongs to root, and all may read it. A file that may be executed in the folder may be in the job.
- These places are refused, with all that is below them: `/proc`, `/sys`, `/dev`, `/run`, `/var/run`,
  `/var/lock`, `/runpool`, `/cache`, `/var/lib/docker`, `/.dockerenv`, and `resolv.conf`, `hosts`,
  `hostname`, `mtab`, `passwd` and `group` of `/etc`.

### Private addresses

The private networks, the networks of this machine, the machine itself and the special ranges, such as
that of the metadata of clouds, are [closed to a job](workflows.md#what-a-job-reaches).
`allowPrivateCIDRs: [10.0.5.10/32]` opens one address of them, for the jobs of a profile or of every
profile. Name the narrowest range that serves.

- **A range does not open what is of this machine inside it:** its own addresses, the networks of its
  containers, and the known addresses by which clouds serve their machines. Each opens only by a range that
  is exactly it or a part of it: at `10.0.5.7`, `10.0.5.0/24` opens the neighbours, and `10.0.5.7/32` the
  machine.
- **A range is refused** when it is wider than one that Runpool always closes, as `10.0.0.0/7` is wider
  than `10.0.0.0/8`, when it is whole inside a range of `network.denyCIDRs`, and when no connection leads
  to it, as for loopback and multicast. In `169.254.0.0/16`, one address at a time is allowed.

### `targets`

Each entry offers profiles to addresses of GitHub.

| Field | Type | Default | What it does |
| --- | --- | --- | --- |
| `urls` | list of addresses, one or more | required | Repositories, or organizations and enterprises. Never both kinds in one entry |
| `runnerGroup` | text | required for organizations and enterprises, refused for repositories | The runner group, as GitHub shows its name |
| `credential` | name of a credential | required | It has `githubTokenFile` or `githubApp` |
| `profiles` | list of names, one or more | required | The profiles that these addresses may ask for, each name as its profile writes it |
| `cacheVolume` | boolean | `false` | Gives each repository [volumes that stay between its jobs](#cachevolumes). For repositories alone |
| `unsafePublicRepositories` | boolean | `false` | Accepts each public repository of `urls`, or a runner group that lets them in. Without it that address gets no jobs. Refused with `cacheVolume: true` |

An address is `https://HOST/OWNER/REPOSITORY`, `https://HOST/ORGANIZATION` or
`https://HOST/enterprises/NAME`. `HOST` is `github.com`, a host of ghe.com or a GitHub Enterprise Server.

**Any other host is taken for an Enterprise Server, and the credential of the entry is sent to it,** also
when its name is only typed wrongly. `doctor --config-only` warns of each such host and sends nothing: use
it before `serve`, and before `doctor` without that option. The server has to be 3.21 or later, or 3.18 or
later [with a flag that its administrator turns on](https://github.com/actions/scaleset#github-enterprise-server).
An older one drops the words of a profile, which then gets no job there: `status` says `scale_set_refused`.

- A repository stands once in the file, and an organization or an enterprise once with each runner
  group.
- Every profile is offered by an entry, and every credential is used.
- Each address, runner group and profile together have one scale set at GitHub.
- The account of a person is no organization, and has no runner groups: name its repositories.

The runner group of an organization decides, at GitHub, which of its repositories may ask. A label does not:
whoever may write a workflow there may ask for any profile of the entry. Groups beside `Default` need a paid plan.

**A public repository gets no jobs,** since anybody may open a pull request there and have his code run on
this machine. The same goes for a runner group that lets public repositories in. `status` says
`public_repository`, and the other addresses of the entry go on. `unsafePublicRepositories: true` accepts it
for all of them, so give a public repository an entry of its own. Runpool asks GitHub as it starts and each
hour, and ends no job that runs. **Take the address out before you make a repository public:** until Runpool
asks again it takes the jobs.

### `credentials`

Each has a name and one of three forms, all in [the second example](../internal/config/testdata/everything.yaml).

| Field | Type | Default | What it does |
| --- | --- | --- | --- |
| `name` | small letters and digits, with single hyphens between them, up to 64 characters | required | What `credential` and `imageCredential` name |
| `githubTokenFile` | path | one of the three | A file with a token of GitHub |
| `githubApp` | mapping | one of the three | A GitHub App that is installed in the account of the target |
| `githubApp.clientID` | text | required in `githubApp` | Its client ID |
| `githubApp.installationID` | whole number, `1` or more | required in `githubApp` | The number of that installation |
| `githubApp.privateKeyFile` | path | required in `githubApp` | A file with a private key of the App |
| `registry` | mapping | one of the three | A login at the registry that has the image of a profile |
| `registry.username` | text with no `:` | required in `registry` | The user |
| `registry.passwordFile` | path | required in `registry` | A file with his password or his token |
| `unsafeFilePermissions` | boolean | `false` | Accepts a file that others than its owner may read or change. It gives a warning |

The configuration names the secrets and never has them. A path is whole, from `/` on, as the controller
sees it in its container, where [the folder `secrets`](install.md#the-files) is `/run/secrets/runpool`.
Each one is in a regular file of at most 1 MiB **that belongs to root, with the mode `0600`.** The controller
is root with no capability, so a file that only another user may read is closed to it, and it refuses one
whose mode gives anything to its group or to others. The error has the commands that correct it.

- [Installation](install.md#2-let-runpool-into-github) says how to make a token or an App, and what GitHub
  has to permit to it. `doctor` without `--config-only` tries it.
- The secret of one file goes to one host. A token for github.com and `ghcr.io` needs two files.
- An App has one installation for each account, so each account needs a credential of its own.

### `cacheVolumes`

With `cacheVolume: true` a job finds a volume of its repository at `/cache`, which stays when the job
ends. [The cache volume](workflows.md#the-cache-volume) says what a job may expect of it.

| Field | Type | Default | What it does |
| --- | --- | --- | --- |
| `cacheVolumes.maxSize` | size, more than `0B` | `150GiB` | The most that all volumes take together |
| `cacheVolumes.maxSizePerRepository` | size, more than `0B`, up to `maxSize` | `15GiB` | The most that the volumes of one repository take together |
| `cacheVolumes.unusedFor` | time | `720h` | How long a volume stays that no job uses |

A default counts too: a `maxSize` under `15GiB` needs a `maxSizePerRepository` beside it.
**These three limits are checked and not applied yet:** no volume is removed for them.

### `history` and `log`

| Field | Type | Default | What it does |
| --- | --- | --- | --- |
| `history.maxAge` | time | `2160h` | How long the record of a runner that ended is kept. `0h` keeps none. Old records go once an hour |
| `log.level` | `debug`, `info`, `warn` or `error` | `info` | The least that is logged |
| `log.format` | `json` or `text` | `json` | The form of each line |

### `network`

| Field | Type | Default | What it does |
| --- | --- | --- | --- |
| `network.denyCIDRs` | list of ranges | none | What no job reaches. It wins over every `allowPrivateCIDRs` and over the next field |
| `network.unsafePrivateNetworks` | boolean | `false` | Opens the private networks, and those that this machine is on, to every job |

`unsafePrivateNetworks` leaves closed this machine, the networks of its containers, the known addresses by
which clouds serve their machines, and the special ranges, such as `100.64.0.0/10` and `169.254.0.0/16`.
Those open [by `allowPrivateCIDRs` alone](#private-addresses). `doctor` warns while the field is `true`.

## The folder `files`

The files of `files` lie in a folder of that name beside the configuration, `/etc/runpool/files`, which
on the machine is [`files` beside `compose.yaml`](install.md#the-files). Only a profile with files needs it.

- A value may be a path inside the folder, as in `java/settings.xml`. A link is followed when it is
  relative and stays inside. The folder itself may be a link.
- Runpool has to be able to read each file: `chmod a+r` gives that, and `chmod a+rx` for the folder.
- A file has at most 1 MiB. Those of one profile have at most 16 MiB, each counted at every place where
  it goes. Those of all profiles have at most 64 MiB, each counted once. What is larger belongs in an
  image.
- A file with a private key in it is refused. No other secret belongs there either: every job of the
  profile can read it.

A wrong file closes the profiles that have it, and no other. `doctor` and `status` say which line of the
configuration names it, and what is wrong.

## What a workflow writes

A job goes to a profile that has every word of its `runs-on`, in any order and case. When several have them
all, GitHub chooses. [Ask for a runner](workflows.md#ask-for-a-runner) has each form: a name, labels, a
runner group and a matrix. A job for which no profile has every word
[waits at GitHub](workflows.md#a-job-that-stays-queued), and nobody is told.

## What takes effect when

Runpool reads the configuration and the folder `files` once, when `serve` starts. A change of either needs
[a restart](operations.md#start): [check the file](#check-a-file) before.

**The jobs that run go on as they began, but for their network, which follows the new file.** What
`allowPrivateCIDRs` does not open any more, or `network` closes, closes to them too, also in an open
connection. A job whose profile left the file reaches no private address.

**Until the restart, `docker compose exec` may show the former `config.yaml`.** Docker mounts that file by
itself, so when an editor puts a new one in its place, a container that runs goes on with the old one, and
so do `doctor` and `status` in it. `docker compose run` makes a container that has the new one. The
folders `files` and `secrets` are mounted whole, and a container sees at once what changes in them.

These are followed with no restart:

| What | When |
| --- | --- |
| The secret in the file of a credential | Once GitHub or the registry refuses the one before |
| The image of a tag | Each hour, once the new one is checked |
| The networks of this machine | At each change, and each minute. Jobs that run follow it |
| The free space of its disks | Every 30 seconds |

- **A new `image`** has to be pulled and checked. The jobs of the profile wait at GitHub until then.
- **A profile or an address that leaves the file** loses its scale set at GitHub once its runners are
  over. Runpool deletes it by any credential that the file still has for that host and that opens the
  address. When none does, [`status` says so](operations.md#github), and in the end the scale set stays at
  GitHub until a person deletes it.

## How the file grows

A file that a release of version 2 accepts means the same in every later one:

- a new field is optional, and a file without it keeps its meaning;
- a default does not change, but for the image of a profile that names none, which [comes with the release](#images);
- a value may get a second, longer form, and the short one keeps its meaning;
- a refusal may leave, and none is added. A limit may grow, and never shrinks;
- a label that GitHub publishes later for its own machines is not refused.

An older release refuses a field that it does not know: before you go back to one, take that field out.
