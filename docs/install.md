# Installation

From a Linux machine with Docker to a finished job, in about eight commands. To move a machine that has
Runpool 1.x, follow [Upgrade from 1.x](upgrade-from-1.x.md).

**A job is as strong as root on the machine that runs it.** Give Runpool a machine of its own, and only
repositories whose authors you would let log in there as root. Leave public repositories on GitHub's machines,
since a stranger may open a pull request in them. The [threat model](threat-model.md) says what Runpool
protects and what it does not.

## What the machine needs

- **Linux** on amd64 or arm64, with cgroups 2.
- **Docker Engine 29.10.1 or newer,** which runs as root and has no `userns-remap`, with its plugin Compose.
  Docker says how to install both on [each distribution](https://docs.docker.com/engine/install/).
- **Room for a job, and for the rest of the machine.** The example of this page needs 2.5 processors, 8 GiB of
  memory and more than 20 GiB of free disk. A machine that is sold with 8 GB has less than 8 GiB for Linux: give
  the profile less memory there.
- **A way out to the internet.** No port has to be open. When the only way is a proxy, [say so in three
  places](#behind-a-proxy).
- [`live-restore`](operations.md#live-restore) in Docker, unless a restart of Docker may end the jobs that run.

See what it has:

```bash
docker info --format '{{.ServerVersion}}, cgroups {{.CgroupVersion}}, {{.SecurityOptions}}'
docker compose version
```

```text
29.10.1, cgroups 2, [name=apparmor name=seccomp,profile=builtin name=cgroupns]
Docker Compose version v5.8.1
```

With `name=userns` in that list no job begins, and `name=rootless` is not supported. When Docker denies you its
socket, put `sudo` before each `docker` of this page.

## 1. Get the files

```bash
mkdir runpool && cd runpool &&
curl -fLO 'https://github.com/rhobuild/runpool/releases/latest/download/{compose,config}.yaml'
```

Keep this folder, and type every other command in it. Never use the `curl` alone there: it writes the example over
your `config.yaml`. An [update](operations.md#update) gets `compose.yaml` alone.

### The files

The container has other paths than the machine, and `config.yaml` names those of the container:

| Beside `compose.yaml` | In the container | What it is | Variable for another place |
| --- | --- | --- | --- |
| `config.yaml` | `/etc/runpool/config.yaml` | The [configuration](configuration.md). It has no secret, so leave it readable by all | `RUNPOOL_CONFIG_PATH` |
| `secrets/` | `/run/secrets/runpool` | The [secrets](configuration.md#credentials), each in a file of root with the mode `0600` | `RUNPOOL_CREDENTIALS_PATH` |
| `files/` | `/etc/runpool/files` | The [files that a profile gives to its jobs](configuration.md#the-folder-files), when one does | `RUNPOOL_FILES_PATH` |

So `/run/secrets/runpool/token` is `secrets/token`. Docker does not start the container without the first two,
and makes an empty `files` when there is none.

A path in one of these variables that does not begin with `/` is counted from the folder of `compose.yaml`. Write
the variable in a file `.env` there, which Compose reads at each command. One that the shell has too wins over
that file.

### The image

The `compose.yaml` of a release names its image by its digest, and there is nothing to set. The
[one of the repository](../deploy/compose/compose.yaml) takes the image from `RUNPOOL_IMAGE`, and every
`docker compose` command stops while that is not set:

```text
error while interpolating services.runpool.image: required variable RUNPOOL_IMAGE is missing a value: set it to the image of a release of Runpool, by its digest
```

Only with that file, write the image in `.env`, and change this line for an update or to go back:

```text
RUNPOOL_IMAGE=ghcr.io/rhobuild/runpool@sha256:DIGEST
```

### Behind a proxy

When the machine reaches the internet by a proxy alone, each of these has to be told of it:

- **The controller,** which asks GitHub. Write this under the service `runpool` in `compose.yaml`:

  ```yaml
      environment:
        HTTPS_PROXY: http://proxy.example.internal:3128
  ```

- **Docker,** which pulls the images, by [settings of its own](https://docs.docker.com/engine/daemon/proxy/).
- **The jobs,** by [`env`](configuration.md#variables), and by [`allowPrivateCIDRs`](configuration.md#private-addresses)
  when the proxy has a private address. [This example](../internal/config/testdata/everything.yaml) has both.

## 2. Let Runpool into GitHub

It needs one permission, by which it adds runners. Where that is depends on who asks for the jobs:

| Address in `targets` | Permission |
| --- | --- |
| A repository | *Administration*, of the repository permissions: *Read and write* |
| An organization | *Self-hosted runners*, of the organization permissions: *Read and write* |
| An enterprise | The scope `manage_runners:enterprise` of a classic token. GitHub opens the runners of an enterprise neither to an App nor to a fine-grained token |

Give no other. To one of the repository GitHub adds *Metadata: Read-only* by itself. *Administration* also changes
the settings of the repository, and GitHub has no smaller permission for its runners, so guard the secret as you
guard those.

For a repository or an organization choose one of the two. An App is of the account, and goes on when a person
leaves. A token takes less time to make, is of one person, and ends on its date. An enterprise takes a classic
token alone.

### By a GitHub App

1. In the settings of the account that has the repositories, yours or that of the organization, open
   *Developer settings*, *GitHub Apps*, and choose *New GitHub App*.
2. Give it a name, and as *Homepage URL* the address of your account. Under *Webhook*, take the mark out of
   *Active*: Runpool asks GitHub, and GitHub never calls it.
3. Give it the permission of the table. Under *Where can this GitHub App be installed?* choose *Only on this
   account*, and then *Create GitHub App*.
4. Its page shows the *Client ID*. Write that down.
5. Make a private key, under *Credentials*, *Key pairs*, *New key*. The browser saves a file that ends in `.pem`,
   and GitHub [keeps no copy](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/managing-private-keys-for-github-apps).
6. Under *Install App*, choose *Install* beside the account, then *Only select repositories*, and name those of
   `targets`. GitHub does not ask for repositories when the App has the permission of an organization alone: there
   [a runner group](configuration.md#targets) says which ones may ask.
7. The address of the page that follows ends with the number of the installation, as in
   `https://github.com/settings/installations/12345678`. Write that down too.

Put the key in its file. Type this, paste all the text of the `.pem` file, press Enter and then Ctrl+D:

```bash
sudo sh -c 'umask 077 && mkdir -p secrets && set -C && cat > secrets/app.pem'
```

When that file is there already, the command says so and writes nothing: after a wrong paste, use
`sudo rm secrets/app.pem` first. Once the key is in it, delete the file that the browser saved. In `config.yaml`,
put this in the place of `credentials`, with your client ID and the number of your installation:

```yaml
credentials:
  - name: github
    githubApp:
      clientID: Iv23liEXAMPLE
      installationID: 12345678
      privateKeyFile: /run/secrets/runpool/app.pem
```

### By a token

In your own settings open *Developer settings*, *Personal access tokens*, *Fine-grained tokens*, and choose
*Generate new token*. As *Resource owner* choose the account that has the repositories. An organization may have to
[approve the token](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens)
first. What you choose next depends on the addresses in `targets`:

- **Repositories:** *Only select repositories*, with those of `targets`, and the permission of the table.
- **An organization:** the permission of the table. Leave the choice of repositories as it is: a
  [runner group](configuration.md#targets) says which ones may ask.
- **An enterprise:** *Tokens (classic)* in the place of *Fine-grained tokens*, with the scope of the table alone.

Put it in its file. Type this, paste the token, press Enter and then Ctrl+D:

```bash
sudo sh -c 'umask 077 && mkdir -p secrets && set -C && cat > secrets/token'
```

`config.yaml` names that file already. The command writes over no file that is there: after a wrong paste, use
`sudo rm secrets/token` first. Before the token ends, put the new one in `secrets/token.new` by the same command,
and then in the place of the old one, which needs [no restart](configuration.md#what-takes-effect-when):

```bash
sudo mv secrets/token.new secrets/token
```

## 3. Say who may ask, and for what

Open `config.yaml` and change two things:

- **`urls`,** with the address of your repository in the place of the example. Read it twice:
  [the secret goes to the host that it names](configuration.md#targets);
- **`cpu` and `memory`** of the profile, and the `reserve`, when the machine has another size.

`runpool-standard` is the name of the profile, and the word by which a job asks for it. The
[configuration](configuration.md) has every other field, and says what an address of an organization needs.

## 4. Check it, and start

```bash
docker compose run --rm runpool doctor
```

It looks at the configuration, the machine and GitHub, and takes some minutes, since it also
[tries whether a job can get out](operations.md#start). It is right when no line begins with `bad` or
`not looked at`. These are some of its lines:

```text
good           the configuration: /etc/runpool/config.yaml is read whole, and nothing in it is refused
warning        the isolation: with isolation: none a job is as strong as root on this machine: take jobs here only from repositories whose workflows you would run on it yourself
good           the credential github: its file can be read, and has a secret in it
good           the container engine: docker 29.10.1 is supported
good           the profile runpool-standard: this machine has room for a job of it
good           the address https://github.com/example-person/website: the credential github opens it
good           runs-on: runpool-standard at https://github.com/example-person/website: a controller makes its scale set
```

The warning about the isolation is always there. Another `warning` does not keep the controller from serving: read
it, and decide whether it may stay. Correct each line that begins with `bad` or `not looked at`, and use the command
again. Then start the controller, and ask how it is:

```bash
docker compose up -d
docker compose exec runpool /runpool status
```

In the first minutes it says that new jobs `do not begin here: starting`. Meanwhile it pulls the image in which
jobs run, tries it and checks the machine. Ask again until the page begins like this:

```text
Nothing needs a person.

Controller: running
  Instance    b7f3c1d2
  Version     v2.0.0, that of this command
  Seen alive  10 seconds ago
  New jobs    begin here since 2026-12-29 09:26 UTC (4 minutes ago)
```

When something is wrong, the page begins with it and with what to do. `docker compose logs runpool` has the rest.

## 5. Run the first job

Copy [the example workflow](../deploy/workflows/example.yml) to `.github/workflows/example.yml` of the repository
that `config.yaml` names, in its default branch. There, under *Actions*, choose *example* and then *Run workflow*.

In the log of the job, *Set up job* has the name of the runner, which begins with `runpool-standard-`, and
*Start a container* ends with this line:

```text
hello from a container of this job
```

At the end of its page, `status` now has the job:

```text
Last jobs: 1 of 1, the newest first, with their end in UTC
  2026-12-29 09:29  succeeded  example-person/website: build (run 16273849502)
                    asked for [runpool-standard], got runpool-standard for 40
                      seconds
```

A job that goes on waiting has [a reason that you can find](workflows.md#a-job-that-stays-queued).

## Where to go next

| Page | For |
| --- | --- |
| [Configuration](configuration.md) | More profiles, an organization, images, files and variables of the jobs |
| [Write a workflow](workflows.md) | What a job asks for, gets and reaches |
| [Operations](operations.md) | To update, watch, repair and remove Runpool |
| [Threat model](threat-model.md) | What to do before you give it a second repository |
