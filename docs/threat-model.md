# Threat model

This page is for whoever decides whether to give Runpool a machine, and which repositories may use it. It
says what Runpool protects, from whom, and where that ends.

**A job is as strong as root on the machine that runs it.** Everything else on this page follows from that:

- Runpool keeps jobs that you trust out of each other's way, out of your private networks and clean from
  one to the next. It does not contain a job that wants to get out.
- Give it a machine of its own, and only repositories whose authors you would let log in there as root.
- Keep public repositories out, since a stranger may open a pull request in them.

## What is protected, and from whom

| What | From a job that does not use its strength as root | From one that does |
| --- | --- | --- |
| The machine, and what else runs on it | Yes, but for its disk and for an address of it that the configuration opens | No |
| The credentials of GitHub and of registries that the controller holds | Yes | No |
| The other jobs, their files and their cache volumes | Yes, but for what stays in a cache volume for the jobs of one repository | No |
| The private networks, and the known metadata services of clouds | Yes, but for what the configuration opens | No |
| The processors, the memory and the processes of the machine | Yes, by the size of the profile | No |
| The disk of the machine | No: jobs share it with no limit for each | No |
| What the job itself was given: its source, its secrets, its variables | No: it may send them to any public address | No |

The first column is for mistakes, for tools that look around, and for code that attacks what it can reach
over the network. The second is for whoever knows that the job is root and acts on it. Nothing in Runpool
stops him, and no option makes it do so.

Whoever may use Docker's socket on the machine, change the configuration or read its secrets is trusted
wholly. So are GitHub, Docker, the kernel, and the author of each image that a profile names.

## What a job is

`none` is the only value that `isolation` takes. The container of a job is privileged:

- It has every capability and the devices of the machine, and shares its kernel. No user namespace stands
  between root in the container and root on the machine.
- Its steps run as the user of the image. In GitHub's image that user has `sudo` with no password. The
  steps also have the socket of the job's own Docker, which runs as root, so a user with no `sudo` changes
  nothing.

This is what lets a job run a Docker of its own, with builds, `container:` and `services:`. An engine that
remaps the users of its containers (`userns-remap`) cannot give it, and no job begins there. A Docker that
does not run as root is not supported.

Runpool gives a job no folder of the machine, and not the socket of the machine's Docker. This keeps a job from
using them by mistake, and does not stop one that uses its strength.

## What holds for a job that does not use that strength

### The network

| What holds | By what |
| --- | --- |
| A job hears no other job and is heard by none | Each has a Docker network of its own, internal, with no IPv6, and only its gateway is there with it |
| The machine does not hear it on that network either | The network hangs from an interface that leads nowhere |
| All that leaves goes by the gateway | The job has no other way out. When its gateway ends, it goes on and reaches nothing |
| The gateway refuses what is closed | It judges the address of each packet, whatever the name or the protocol. Its rules are read back from the kernel before the runner gets its credential |
| The gateway is not in the hands of the job | It is another container, from the image of Runpool, with a read-only root and `NET_ADMIN` as its only capability. No step runs there |
| Nobody connects to a job from outside | The gateway lets in only what answers the job |

These are closed unless the configuration opens them, and
[What a job reaches](workflows.md#what-a-job-reaches) says it for the author of a workflow:

- the private ranges, `10.0.0.0/8`, `172.16.0.0/12` and `192.168.0.0/16`;
- the ranges with a special use, among them `169.254.0.0/16`, by which most clouds serve the metadata and
  the credentials of a machine, and `100.64.0.0/10`;
- the other known addresses by which clouds serve their machines, `100.80.80.80`, `100.96.0.96`,
  `100.100.100.200`, `168.63.129.16` and `192.0.0.192`. A wider range that is opened leaves them closed. A cloud
  may also serve its machines from a private address, such as that of its router, which is not among these: name it
  in `network.denyCIDRs` before you open a range that has it, or set `unsafePrivateNetworks`;
- each address of the machine, each network that its interfaces, its routes and its rules name, and the
  networks of its Docker, also with public addresses.

What `network.denyCIDRs` names is closed too, and nothing opens it.

The controller reads the networks of the machine at each change and each minute, and gives them to the
gateways of the jobs that run. While they are not known, no new job begins. A gateway that has been without
them for 10 minutes is ended, and its job reaches nothing. A restart with another configuration
[reaches the jobs that run](configuration.md#what-takes-effect-when) too.

What the network does not do:

- **It does not look at what goes out.** Any public address that is not closed above is open, by any port. A
  job can send there all that it can read.
- **It does not filter names.** The gateway hands each question to the resolver of the machine's Docker. So
  private names resolve, and a question may carry what the job writes in it to whoever serves that name.
- **It does not know every network.** One of public addresses that the machine does not name is open:
  [The network of the machine](operations.md#the-network-of-the-machine) says which those are.
- **It is not renewed without a controller.** A network that the machine joins meanwhile is open to the jobs
  that run, unless its range was closed already, as the private ranges are.
- **It judges no port.** `allowPrivateCIDRs` opens every port of its addresses to each job of its profile.
  `unsafePrivateNetworks` opens to every job every port of the private ranges and of each network that the
  interfaces, the routes and the rules of the machine name, also those with public addresses.
  [Network](configuration.md#network) says what it leaves closed.
- **It does not tell jobs apart outside.** Every job leaves with the address of the machine. A public service that
  lets in by that address lets in every job of every profile, so have it ask for a credential too.

### Size and time

The kernel holds the job and its gateway together to the processors, the memory, the swap and the number of
processes of the profile. When Docker says that the kernel has no such limit, the job does not start.
`jobTimeout` ends a job that goes on too long, while a controller runs.

The disk has no limit for each job. `reserve.freeDisk` stops new jobs, and not the ones that run:
[Disk](operations.md#disk).

### From one job to the next

A container takes one job. When the job ends, Runpool removes its containers, its network, and the volume with
all that its Docker pulled and built. It removes only what has the labels of its instance and of that
runner, and reads them again before each removal.

**The cache volume is what stays,** in a repository whose entry has `cacheVolume: true`. It goes to jobs of
that repository alone, and to one at a time. Inside the repository nothing is kept apart: a job of any
branch leaves files that the next one reads, also a job that makes a release. Give no volume to a repository
where somebody can have a workflow run and may not change what is released.

## What nothing here stops

- **A job that uses its strength as root has the whole machine.** Neither its network nor its limits are a
  wall for it, and it may reach the credentials of the controller, the other jobs and the networks where the
  machine is.
- **It may leave something behind.** Runpool removes the container of a job, and does not look at what the
  job did to the machine.
- **Runpool does not notice it.** Nothing in it looks for such a job, and the output of a job is at GitHub and
  not in the log of the controller.

After such a job, restarting or updating Runpool repairs nothing. Install the machine again, and change every
credential that was on it, with those that other jobs were given there.

## What the controller holds

The controller is a container that runs as root, with Docker's socket. **Whoever controls it controls the
machine.** Its image has no shell, and it listens on no port but for the minutes of the
[check at each start](#what-is-checked-at-each-start).

| What it holds | Why | What a job is given of it |
| --- | --- | --- |
| Docker's socket of the machine | To make and remove containers | Nothing. The Docker of a job is its own |
| The token of GitHub, or the key of the App | To make scale sets and runners | Nothing |
| The credential of one runner, which GitHub makes for it | It joins one runner to GitHub, for one job | Its own. The steps can read it |
| The logins of registries | To pull the images of the profiles | Nothing |
| The configuration | It says what to serve, and to whom | The variables and the files of its profile, which every step can read |
| The state | The runners, the images and the history | Nothing |
| The network of the machine | To know what a job must not reach | Nothing |

- **The secrets stay in their files.** The configuration names a file and never holds its text. The
  controller refuses a file that others may read or change, unless `unsafeFilePermissions` accepts it.
- **They are not written.** The state has no secret in it, and in the log and in errors one shows as
  `[hidden]`. The credential of a runner goes to its container by the standard input, and is not in what
  `docker inspect` shows.
- **The secret of one file goes to one host.** GitHub is asked by HTTPS alone. The login of a registry is
  handed to the machine's Docker, whose settings say how it speaks to that registry. Docker also gives it to a
  mirror of the registry, when the owner of the machine has set one.
- **The secrets of a workflow do not go through the controller.** GitHub gives them to the runner.

## Who may ask for a job

GitHub decides who may ask, and Runpool runs what it is sent:

| In `targets` | Who may ask |
| --- | --- |
| A repository | Whoever can have a workflow run there, such as who may push, and the author of a pull request when the settings of the repository allow it |
| An organization or an enterprise | The same, in each repository that its [runner group](workflows.md#a-runner-group) admits. `runnerGroup` is required, so no machine is offered to all of them by a field that was left out |

- **A public repository gets no jobs,** nor does a runner group that lets public repositories in, unless its
  entry has [`unsafePublicRepositories: true`](configuration.md#targets). Runpool asks GitHub as it
  starts and each hour. So for up to an hour after a repository becomes public, and for longer while GitHub
  does not answer, its jobs are taken.
- **A pull request from a fork may run the code of a stranger.** GitHub
  [advises against](https://docs.github.com/en/actions/reference/security/secure-use) runners of your own in a
  public repository for that reason. In a private one, see whether its settings run the workflows of forks.
- **A label is no protection.** Whoever may ask for one profile of an entry may ask for all of that entry. A
  profile that opens a private network belongs in an entry with only the repositories that need it.
- **Repositories on one machine have to trust each other,** since a job of one can act as root on what the
  others use. Where they do not, give each group of them a machine of its own.

## Images

| Image | Where it comes from | What decides its content |
| --- | --- | --- |
| Runpool: the controller and the gateways | The release. Its base is a distroless image named by digest | The digest in the Compose file of the release. With [the one of the repository](install.md#the-image), what you give to `RUNPOOL_IMAGE`: the content of a tag may change |
| Jobs of a profile with no `image` | GitHub's image of the runner | A digest that is written in the release of Runpool. A new runner, with its Docker, comes with a new release |
| Jobs of a profile with `image` | The registry that it names | With a tag, whoever may push to it. With a digest, nobody after you |

- **A tag is followed.** Runpool asks for it at each start and each hour, and new content then runs as root on
  the machine, with nobody asked. Trying it is already running it. Name a digest when the registry is not as
  well guarded as the machine.
- **Runpool verifies no signature,** of any image. Docker verifies that what it pulls is what the digest says.
- **An image is tried and not judged.** Before it serves, Runpool sees that its runner, its Docker and a build
  work. It does not look for known vulnerabilities.
- **The gateway never comes from the image of a profile.** The helper that starts the runner, and the
  `iptables` beside it, are copied from Runpool's image too.

## What is checked at each start

The controller has the machine checked in each start, before its first job. Containers with the rights of a
job try what a job must not do:

| Property | What was seen when it passes |
| --- | --- |
| `host_hears_no_job` | The machine listened on all its addresses, and heard no job but where the profile opens it |
| `network_is_closed` | The network of each job hangs from an interface of its own that leads nowhere, and the machine has no address in it |
| `jobs_hear_no_other` | A job heard nothing of what was sent to it from the network of another |
| `nothing_leaves_without_gateway` | A job whose gateway had ended reached neither the machine, nor another job, nor the outside |
| `gateway_refuses_closed_ranges` | The gateway refused the machine, but where the profile opens it, and one address of each closed range to which a job can send |
| `gateway_lets_out` | A job reached the server of GitHub, or its proxy, by the gateway |
| `limits_hold` | The kernel has, for each container of the check, the limits that Docker was asked for |

When one fails, or the check cannot be made, no new job begins, `status` says why, and the check is made again
until it passes. Each minute the controller also asks whether Docker and the machine are still the ones that it
found at its start. When one is not, as after an update of Docker, the controller ends, and its next start makes
the check again. `doctor` makes the same check while no controller runs.

### What no check shows

- That a job which uses its strength as root is kept in. It is not.
- What changes after the check and that Docker does not tell, such as a rule of the firewall that somebody
  adds by hand.
- That each profile is right. The check stands in the place of one job, with the policy of its profile, and
  has an image and small limits of its own.
- That the limits hold under load. They are read, and not exhausted.
- That the machine does not hear a job by a way that its own firewall closes to every container. There the
  check rests on the form of the network, and the log says by which ways.
- Which networks the machine does not name, and what an image has inside.

## What you have to do

1. **Give Runpool a machine of its own,** with no other service, no data that you would miss, and no
   credential that it does not need. In a cloud, that includes the role of the machine.
2. **Put it in a network where root on it may do little.** The rules of the gateway do not hold a job that
   uses its strength. Only what stands outside the machine can, such as a firewall.
3. **Choose the repositories,** and the runner group, as [above](#who-may-ask-for-a-job). See who may push to
   each, and who may change the group.
4. **Give the credential the least that serves:** a GitHub App installed only where it is used, with
   [the permission that Runpool needs](install.md#2-let-runpool-into-github) and no other. A login of a registry
   only has to read.
5. **Guard the files.** [The secrets](configuration.md#credentials) are for root alone. Nobody but an administrator
   may change the configuration, or use Docker's socket and the volume of the state. Encrypt the swap of the
   machine, or give it none: what a job or the controller has in memory may be written there.
6. **Put no secret in `env`, `files` or an image.** Every job of the profile can read them.
7. **Name the networks that the machine does not,** in [`network.denyCIDRs`](configuration.md#network), and
   open the narrowest range that serves.
8. **Update** the kernel, Docker and Runpool, and build your own images again for each release of the runner.

## Report a vulnerability

Report it in private, as the [security policy](../SECURITY.md) says, and not in a public issue.

- **It is a vulnerability** when something that this page says holds does not. Such are a job that passes one of
  these walls without its strength as root, a secret that is where this page says there is none, and the
  removal of something that is not Runpool's.
- **It is not one** when a job does what this page says that nothing stops.
