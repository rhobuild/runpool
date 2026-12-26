# Continuous integration

What each gate proves, where it runs, and the names the workflows use.
[Repository settings](repository-settings.md) holds the half that lives in
GitHub rather than in this tree.

## The gates

Every gate is a job. A gate that needs a real Docker daemon says so, because
that is what decides which machine can run it.

| Workflow | Job | Proves | Runs on |
| --- | --- | --- | --- |
| `ci` | `dependency changes` | No dependency change brings a known-vulnerable or unreviewed module | Hosted, pull requests only |
| `ci` | `the tests of the Go tree` | `go tool check test`: the shuffled suite with the race detector, and a test that refuses each [planted fault](../../CONTRIBUTING.md#planted-faults) | Hosted |
| `ci` | `the Go code, the workflows and the scripts` | `go tool check lint`: the rules of the Go code and its form, the workflows and the shell scripts | Hosted |
| `ci` | `the programs and the generated files` | `go tool check build`: the programs built for each platform, the configuration examples, tidy modules, and the generated persistence layer and CLI reference | Hosted |
| `ci` | `the Go tree on macOS (test)`, `the Go tree on macOS (lint)`, `the Go tree on macOS (build)` | `go tool check`, as a contributor runs it there, one part on each machine | Hosted, macOS |
| `ci` | `known vulnerabilities` | `go tool check vulnerabilities`: no package in the build has a known vulnerability | Hosted |
| `ci` | `safety of the workflows` | `go tool check workflow-safety`: no workflow gives a permission, a credential or a script to somebody who should not have it, as [The safety of the workflows](#the-safety-of-the-workflows) tells | Hosted |
| `ci` | `the images of the controller and the capsule` | The Dockerfiles lint and the reference deployment resolves. `go tool check images`: the images of the controller and of the capsule build and hold the programs that were compiled before them, and the one of the controller starts and has no other program, so no shell | Hosted; needs a daemon |
| `ci` | `static iptables (amd64)`, `static iptables (arm64)` | `go run ./build iptables`: the program that writes firewall rules compiles from its pinned sources, asks for no library and has the bytes that its recipe records | Hosted, a machine of each architecture; needs a daemon |
| `ci` | `Docker suites` with the name of one machine | `go tool check docker`: on [the exact engine of that name](#the-engines-by-their-exact-version), the Docker adapter, its cache lanes and disk pressure, a real capsule, its credential channel and the egress sandbox; that no test leaves a container, a network or a volume; and a test that refuses each planted fault that only an engine shows | Hosted, one leg for each name of `check/cell`, on the engine that it installs |
| `ci` | `lifecycle drills` | Install, backup, restore, upgrade and uninstall, end to end | Hosted daemon |
| `ci` | `sqlite durability` | Durability on a named volume, including the disk-full case, across kills; the store of version 2 on a small disk that is filled; and no data race inside the driver in the tests of both, since the hermetic suite compiles the C of the driver without the detector | Hosted daemon |
| `ci` | `hermetic evidence` | Every job above passed, but for `dependency changes`, `static iptables` and the three of the live Docker contracts, which are `Docker suites`, `lifecycle drills` and `sqlite durability`, and each one of Linux is a case of the qualification evidence | Hosted; uploaded for release qualification |
| `ci` | `ci-gate` | Every other job of `ci` passed, as [What a merge waits for](#what-a-merge-waits-for) tells | Hosted |
| `codeql` | `security analysis` | Static security analysis of the built tree | Hosted |
| `contracts-github-actions` | `runner scale set API` | The provider adapter against the real scale-set API | Hosted; weekly and non-qualifying runs from `main` use `upstream-observation`, while qualification and branch validation use the reviewed `upstream-contracts` |
| `report-failures` | `issue of a failing run` | Nothing about the tree: it says in an issue that a run of `main` failed, as [Runs of `main`](#runs-of-main) tells | Hosted; after each run on `main` of a workflow that it follows |
| `skeleton` | `the skeleton on` one machine | Nothing about what ships yet: whether the [skeleton of version 2](../../test/skeleton/README.md) holds on that machine, with the helper of version 2 beside each job | Hosted, one leg for each of four machines; a person starts it |
| `controller-e2e` | `real assignment, SIGKILL, cache and cleanup (portable)` | The exact controller and capsule candidates running real assignments, including crash adoption, on infrastructure that does not depend on the reference host | Hosted, protected `release-qualification` |
| `controller-e2e` | `real assignment, SIGKILL, cache and cleanup (reference)` | The same workload on the exact release platform | Self-hosted, protected `release-qualification` |
| `qualify-release` | `validate release inputs` | The ref is a protected tag, the images are digest-qualified, and the standalone candidate is the tag it claims | Hosted |
| `qualify-release` | `live contracts on the reference host` | Every live suite of what ships, without skips, on the reference host | Self-hosted, protected |
| `qualify-release` | `release-qualification record` | The evidence supports the claim the record makes | Hosted |
| `release` | `validate release tag` | The program built from the commit is the release that the tag names, and the changelog's newest section names the tag being released | Hosted |
| `release` | `capsule candidate`, `controller candidate` | Each platform built on a runner of its own architecture and pushed by digest; the controller also runs there, and the download is the same file as its image | Hosted, one leg per platform, protected `release-candidate` |
| `release` | `capsule index`, `build immutable candidates` | The index serves every platform the run built, and the standalone artifacts exist by checksum | Hosted, protected `release-candidate` |
| `release` | `gate of every change, on the candidates` | Every job of `ci`, whose `Docker suites` judge [the two images of the release](#the-images-of-a-release) and not those that the tree builds | Hosted |
| `release` | `statement of the engines` | Each machine of `check/cell` judged these two images, and no other; `release.json` names their engines | Hosted |
| `release` | `attest and publish qualified artifacts` | The record covers this build, the artifacts match their checksums, and the promoted digests are the qualified ones | Hosted, protected `release` |

The GitHub Actions workflow also runs `github_observation` probes on its
weekly executions and on non-qualifying manual executions from `main`. They
record upstream behavior for capabilities the product does not expose. They
are deliberately excluded from release qualification; a change in an unused
provider behavior must prompt investigation without blocking the release
contract. A branch that needs the live contracts before merge uses
`qualify=true` and waits for the `upstream-contracts` reviewer; a
non-qualifying dispatch from any other branch fails closed at the observation
environment's branch policy.

`ci` and `codeql` run on each pull request, on each change in the merge queue,
on each push to `main`, and weekly on `main`. The weekly run finds what changed
in the machines, in the daemon or in the pinned images when nobody changes the
tree.

The Docker jobs of `ci` have no list of paths. The suites depend on the compiler,
on the modules and on the images as much as on the packages that they test, and a
check that some changes do not get cannot be one that every merge waits for. A release
needs them and also `qualify-release`, since none of their machines is the reference
platform.

### One command for a computer and for GitHub

In `ci`, the jobs that judge the tree alone check it out, install its Go and give
one command, `go tool check`, with what to judge. The job of the images gives it
too, and `Docker suites` for what needs an engine. So a job finds what the same
command finds on a computer.
[The contributor's page](../../CONTRIBUTING.md#development-prerequisites) says how
to run it.

On GitHub each failure is also an annotation on its line of the pull request.
GitHub shows ten for a step, and the tenth says how many more the log has.

The time has three limits, each under the next, so that what hung is named
before the machine is taken away: four minutes for the tests of a package,
twelve for the call and fifteen for the job. `Docker suites` has eight, fifteen and
twenty-four, since its suites go one after the other: some measure the whole machine.
Its job also has the seven minutes that the installation of the engine may take. The
drills and the durability suite have two: ten minutes, which their harness gives
them, and fifteen for the job.

The limit of the call ends what hangs, and is no measure of speed. One machine of
macOS has taken twice as long as another for the same tree, so a limit close to
what a call needs fails trees that hold. A call that takes more than half of it
says so in its last line, and on GitHub in a warning too. That fails nothing, and
is the sign that the call has too much in it: what it judges is then divided, and
the limit stays.

So on macOS, as on Linux, each group of `go tool check` has a machine. `lint` and
`build` share next to no work.

A job never replaces a cache that is there, so the key of each cache names what
the job needs and no other job has. It has the sums of the modules that the job
brings, or a new version of one would be brought in every run and never kept. And
it has one file of its own, or the job that ends first would leave another one
without the rest: the one with the flags that its objects are built with, since with
other flags none of them serves. The action puts the system in the key, so the jobs
of macOS name the files of those of Linux. The tests of `check` hold the sums and
that no two jobs have one key.

### The safety of the workflows

`actionlint`, in `go tool check lint`, says whether GitHub can run a workflow.
[zizmor](https://docs.zizmor.sh/) says what the workflow gives away when it does,
and `go tool check workflow-safety` runs it over the workflows, over the example that
a reader copies, over the fixture of the end-to-end suite and over `dependabot.yml`.
The job of `ci` has `contents: read` and no secret, so it judges the change of a fork
too. A finding of any level fails it. The three fixtures of the contract with GitHub
are left out. Each puts an input inside a script, but only somebody who may write to
the fixture repository gives that input, and the token of the run may do nothing.

- **It is one program on a computer and on GitHub.** `tools/zizmor/requirements.txt`
  has its version and the checksum of each of its files, and Dependabot moves them.
  The check brings it with `pip` to `dist/zizmor`, which git ignores, and takes
  no other version. Without `python3` and its `pip` it ends with 2 and says so.
- **It asks the network for nothing else,** so one tree always has one answer. That
  leaves out what it would ask GitHub about an action: whether its commit is of
  its repository, has a tag, is the one of the version beside it, goes by a name that
  means two things, or has a known vulnerability. Nothing here judges that, so
  whoever reviews an update does.
- **It runs in its form `pedantic`.** The usual one lets a workflow of one job ask for
  every permission, and lets an expression inside a script pass when it takes it for
  harmless.
- **`.github/zizmor.yml` has each rule that is off, and each file that a rule leaves,
  with the reason.** A finding that is right is corrected in the workflow and has no
  line there.
- **Each run plants six faults,** in workflows of its own and under those settings, and
  fails when one of them passes: a token that may write everything, a credential
  that the checkout leaves on the disk, a cache that a release trusts, an action named
  by a tag, the title of a pull request inside a script, and `pull_request_target`.
  The list is `check/exposed.go`. The first four are what a workflow leaves open by
  itself, and by the last two the change of a stranger comes in.

Two things pass zizmor, since a release needs them: a job that may write, and a job on
a machine of ours. `test/tree` refuses both in `ci` and `codeql`, which run what a pull
request wrote. There only what a scan found may be written.

A release takes no cache, by `cache-mode: none` in `release.yml`. GitHub then gives
none to the workflows that it calls either.

### What is tried again

A command that only brings something from a service outside has three tries, ten
seconds apart: a module, an image, the manifest of an index. A push to the
registry has them too, since it leaves the same whether it is done once or
twice. `go tool check` does this by itself, and so do `go run ./build iptables`,
`go run ./build sources`, `check/cell/install`, `internal/ci/statement` and the test
that pulls an image inside a capsule. A step of a workflow does it by
`go tool retry COMMAND`, which ends with the code of the last try. All take the rule
from `check/again`. `docker login` has one try, since the token that it reads is there
once, and an action has those that it gives itself.

Nothing else is tried again. A build, a test or a comparison can fail for a
fault of the tree, and a second try that passes would hide it. So a step that
builds an image first pulls its base, with three tries, and then builds once.
`test/consistency` holds this of the commands that a step writes, and the tests of
`check` hold it of the images that `go tool check` builds. Neither reads the scripts
that a step calls, and those have one try: the drills build the controller image with
no pull before, and they and the durability suite leave to `docker run` the images
that they start.

### The engines by their exact version

A machine of GitHub has the engine that GitHub chose for it, and it changes with no
change here. So each job `Docker suites` installs its own first, from Docker's
repository of packages. The name of the job has five words: the version of the engine,
where it keeps its images, what isolates a container, the Ubuntu and the architecture.
The program then asks the engine what it is, and fails the job when a word of the name
is not true. It ends with 1 for that, and with 2 when it could not tell.

| Machine | Its whole job, in minutes |
| --- | --- |
| `29.10.2-containerd-none-26.04-amd64` | 3.0 to 3.5 |
| `29.10.2-containerd-none-26.04-arm64` | 2.7 to 3.0 |
| `29.10.2-overlay2-none-24.04-amd64` | 2.3 to 3.6 |
| `29.10.2-overlay2-none-24.04-arm64` | 2.9 to 3.0 |
| `29.10.1-overlay2-none-24.04-amd64` | 2.3 to 3.6 |
| `29.10.1-overlay2-none-24.04-arm64` | 2.5 to 3.0 |

Those are the shortest and the longest of three runs of 26 December 2026, the first
ones that had the three suites on each machine: a pull request, the queue and `main`.

- **`check/cell` has the names,** and the tests hold that the legs of the job and the
  rows of this table are the same ones, and that the oldest engine is the oldest one
  that Runpool supports.
- **To move an engine,** change its version there and in the matrix of `ci.yml`. The
  version of `containerd.io` is in `check/cell/install`, and it moves with the newest
  engine. The store of images and the folder of the data are settings that the
  program writes whole, so nothing which GitHub set has a part in them.
- **The packages are named by their exact version,** and apt accepts them by the key
  of Docker, whose checksum is in the program. If Docker changes its key, each of
  these jobs fails and says which one came.
- **A machine with no swap gets half a gigabyte.** One suite fills the swap of a job,
  and GitHub does not say which of its machines have any. The log of the step shows
  the commands when it was so.
- **It runs on a machine that GitHub hosts, and on no other,** since it takes the place
  of the Docker that is there. On a computer it changes nothing and ends with 2.

### The images of a release

The suites start the capsule that the tree builds. A release publishes other bytes: two
images that a job built before and a registry holds. So `release` calls `ci` with their
digests and the version, and each of the machines judges those:

```bash
go tool check docker -cell NAME -controller IMAGE -capsule IMAGE -version VERSION
```

- **It pulls both with no login,** as an operator does. A package that is not public
  stops a release here.
- **The controller says what it is.** By its own `version` it is the release of that
  tag, of the commit of the tree, and it starts the capsule that was given. There is no
  other program in its image, so no shell.
- **The supervisor of the capsule is, byte by byte, the one that the tree compiles.**
  The suites then start that capsule and no other.

When all of it held, and only then, the job leaves `engine.json`: the images, the commit
and what the engine says of itself. It does so for each change too, with no image in it,
so what a release needs is not tried there for the first time. `internal/ci/statement`
reads the six and writes `release.json`, which goes with the release. It ends with an
error, and nothing is published, when one is missing, is of another machine, or judged
other images.

`release.json` also says with which GitHub the calls of the product were tried. `real`
is the last run of `contracts-github-actions` on `main` that ended, whatever it found:
it is no condition. `simulated` is the folder of the suite that each change runs against
the simulated GitHub, and it is empty because there is none yet.

**A person who starts `release` by hand from `main` rehearses this.** The run builds the
candidates under a version that no release has, judges them on the six machines and
writes the statement. It stops before `qualify-release`, so three things are seen only
with a tag: that the record finds the evidence of `ci`, that the draft takes
`release.json`, and the version of a real tag.

### Runs of `main`

Each run of `main` has a group of its own, so a change that lands does not cancel
the run of the one before it, and each commit is judged. The runs do not wait for
each other either.

Nobody waits for the result of a run of `main`, whether a schedule or a landed
change started it, and GitHub writes to one person at most. So `report-failures`
keeps one issue for each workflow that fails there: the first failure opens it,
each later one adds a comment, and it closes when the workflow passes on `main`.
A run that ends after a newer one of its workflow changes nothing, since the newer
one says how `main` stands. Whoever watches the repository hears of the issue,
which is why [the settings](repository-settings.md#actions-and-environments) ask
for a maintainer who does.

It is a workflow of its own because it may write issues. No job that runs the
code under test has that permission, and `test/consistency` holds both that and
the list of the workflows it follows: one that `main` starts by itself and is not
on the list fails the suite.

A release calls `ci`, `contracts-github-actions` and `controller-e2e` rather than
restating them: two definitions of one gate drift, and the one that decides a release
must be the one every change already passed. `release` calls the first, once, and
`qualify-release` the other two. The group of `ci` has the number of its run, so a second
call in one run would share it with the first. `test/consistency` holds that and the
order of the jobs.

## Qualification evidence

Every suite that contributes to a release emits the same JSON manifest. It
binds the suite to the commit and workflow run, records its execution interval
and environment, lists the expected and observed cases, and includes candidate
image digests where that suite consumes them. Reference-host suites embed the
full observed platform facts; hosted suites name the pinned runner image.

The expected case inventory lives in `internal/qualification`. A consistency
test compares each Go suite with that inventory and checks every shell drill
marker, so adding a test without adding it to qualification fails CI. The
assembler rejects a missing or duplicate suite, zero executed cases, any skip
or failure, a missing or unexpected case, inconsistent counters, another
commit or run, another candidate digest, and reference-host facts that differ
between jobs. Publication validates the downloaded record again before it
compares the release build.

Verbose logs remain in the evidence artifact for diagnosis. A non-empty log is
not proof that a suite ran and is never accepted in place of its manifest.

Checks that are not gates in a Go file live beside the code they check.
`test/consistency` holds the ones that tie together values in different
ecosystems — a documented path and the file it names, the release of Go and the
one file that may name it — `test/architecture` holds the import rules, and
`test/tree` holds what each merge waits for and keeps two lists from growing: the
exceptions of `.golangci.yml`, and the words of Docker that still stand outside its
adapter. They run inside the suite, which is why none has a step of its own.

`test/tree` compares each of the two lists with the one of the commit that a
change starts from. On GitHub that is the first parent of the commit under test, in
a pull request, in the merge queue and on `main` alike, so the jobs that run the
tests check out two commits. On a computer it is where the branch left
`origin/main`. Where that commit is missing the test is skipped, and `go tool check`
then ends with 3 and not with 0.

## What a merge waits for

A merge waits for two checks, which GitHub matches by the name of the job:

- **`ci-gate`,** the last job of `ci`. It needs every other job of that file,
  always runs, and fails when one of them failed, was cancelled or was skipped. It
  names each one. Only `dependency changes` may be skipped, and only outside a
  pull request, since it judges what a change adds.
- **`security analysis`,** the one job of `codeql`, a workflow of its own.

When one of the two loses its name, its check never reports, and nobody can merge, an
administrator included.

GitHub takes a job that was skipped for one that passed, and it skips a job when
one that it needs fails. So a job that failed, with no gate that reads its
result, could leave a green check behind. `internal/ci/gate` reads the results,
and `test/tree` refuses each workflow that would leave one unread: a job that the
gate does not need, a gate, another job or a step that a condition may skip,
`continue-on-error`, an event that does not start both workflows or starts them
for some paths alone, and a run that another one may cancel. It also refuses a job
that names a secret, so a pull request from a fork runs every job. A new job of
`ci` goes in the `needs` of `ci-gate`, and a new workflow does not start on a pull
request.

### The merge queue

A change lands through the queue. GitHub joins the change with the newest `main` and
with the changes that wait ahead of it, starts `ci` and `codeql` on the result by
the event `merge_group`, and lands what they judged. So two changes that pass alone
and break each other do not land together.

- The queue takes a check that gives no answer in 30 minutes for one that failed.
  So no job may take that long with those that it needs, by their own limits, and
  `test/tree` holds it.
- `merge_group` has no pull request in its event: a step that reads
  `github.event.pull_request` finds nothing there.
- The commit names as its author whoever opened the pull request. So an update of
  Dependabot lands by [a maintainer's own](repository-settings.md#actions-and-environments).

### The text of the commit

A change lands as one commit, which GitHub writes and signs: its title and its text
are those of the pull request. GitHub puts the signature in the wrong place when a
line of that text begins with the word `committer` and a space, and it breaks the
lines of a description anew. So `message`, a check of `go tool check lint`, refuses
the word wherever a space or the end of a line is on both of its sides. In backticks
it passes.

The check reads the text from the event that started the run, in a pull request and
again in the queue, since a description may change after its checks. A computer has
no such event, so there the check says that it is left to another call. A run that
is started again reads the text of before: after a correction push a commit, or
close the pull request and open it again.

## Names

**A job is named for the subject its gate guards**, not for the tool that
inspects it and not for one of the acts it performs. The name is what a reader
sees in the checks list, next to five others, so it has to say which part of the
tree just passed. A job id is an identifier rather than a label: it is short,
it appears in `needs:`, and it does not have to match the name.

**A step is named as an imperative, in Sentence case, with its article, for the
one act it performs.** `Verify the module is tidy`, not `Module tidy check`;
`Verify the image runs`, not `The image must run`. A check uses `Verify` unless
the tool's own word is the act, as in `Lint the workflows`.

**One act has one name.** The lifecycle drills and the durability suite each run
in two workflows, and the names have to match; where they drifted, the pull
request that ran them side by side is what found it. A
step that does two things gets two names, which is why closing the registry
session is its own step rather than a clause inside a cleanup check.

**A script is named for its subject, under a directory named for its verb or
its domain**: `scripts/drills/lifecycle.sh`, `scripts/contracts/docker.sh`. Two
levels, always. `test/consistency` reads each script that git knows, wherever it
is. An imperative name is reserved for a script another program invokes as a
command, which is why `scripts/qualification/start-jit-runner.sh` keeps its verb.

**A pair of scripts splits by machine.** The driver you run from your own
machine lives under `scripts/`; the half it ships to the host under test lives
beside its suite under `test/`, named `remote-harness.sh`.

In a gate there is no ship: the runner *is* the host under test, so the workflow
cross-compiles the suite and runs that same harness directly. That is what keeps
one suite from having three spellings — the driver's, the pull request's and the
release's. The suites of `go tool check docker` need no harness there: a test makes
true by itself what it needs, and the harness that a release gives those of what
ships holds their limit alone.

Every script carries `#!/usr/bin/env bash`, `set -euo pipefail`, a header saying
what it proves and why it exists, a `# Usage:` line, and the executable bit. All
of them are shellchecked, at any depth, tracked or not.

## Shell, and what is not shell

A script is shell when its job is to run other programs: `ssh`, `tar`, `docker`,
`uname`. It is a Go test or a Go command when its job is to read a file and
decide something — those get parsed with the parser for the format, and they get
tests of their own.

No script calls a second language runtime. Where a Go template can answer, it
does: `docker buildx imagetools inspect --format` prints the platforms an index
serves, so the release verifies its indexes without parsing a manifest.
