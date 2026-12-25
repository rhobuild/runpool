# Continuous integration

What each gate proves, where it runs, and the names the workflows use.
[Repository settings](repository-settings.md) holds the half that lives in
GitHub rather than in this tree.

## The gates

Every gate is a job. A gate that needs a real Docker daemon says so, because
that is what decides whether it can run on a pull request at all.

| Workflow | Job | Proves | Runs on |
| --- | --- | --- | --- |
| `ci` | `dependency changes` | No dependency change brings a known-vulnerable or unreviewed module | Hosted, pull requests only |
| `ci` | `the Go tree, its tests and its generated files` | `go tool check test`: the shuffled suite with the race detector and its coverage floor | Hosted |
| `ci` | `workflows, scripts and containers` | `go tool check lint`: the rules of the Go code and its form, the workflows and the shell scripts | Hosted |
| `ci` | `the programs and the generated files` | `go tool check build`: the programs built for each platform, the configuration examples, tidy modules, and the generated persistence layer and CLI reference | Hosted |
| `ci` | `the Go tree on macOS (test)`, `the Go tree on macOS (lint)`, `the Go tree on macOS (build)` | `go tool check`, as a contributor runs it there, one part on each machine | Hosted, macOS |
| `ci` | `known vulnerabilities` | `go tool check vulnerabilities`: no package in the build has a known vulnerability | Hosted |
| `ci` | `controller image` | The Dockerfiles lint, the reference deployment resolves, and the controller image builds, carries no shell, and runs the program that was built before it | Hosted; needs a daemon |
| `ci` | `hermetic evidence` | Every other job of `ci` passed, but for `dependency changes`, and each one of Linux is a case of the qualification evidence | Hosted; uploaded for release qualification |
| `codeql` | `security analysis` | Static security analysis of the built tree | Hosted |
| `integration-docker` | `moby adapter, cache lanes and disk` | The Docker adapter, cache lanes and disk pressure against a real daemon | Hosted daemon; path-filtered on pull requests, on every push to `main`, and weekly |
| `integration-docker` | `outer capsule, JIT and the egress sandbox` | A real capsule, its credential channel and the egress sandbox, leaving no managed object behind | Hosted daemon |
| `integration-docker` | `lifecycle drills` | Install, backup, restore, upgrade and uninstall, end to end | Hosted daemon |
| `integration-docker` | `sqlite durability` | Durability on a named volume, including the disk-full case, across kills, and no data race inside the driver in the tests of the store, since the hermetic suite compiles it without the detector | Hosted daemon |
| `contracts-github-actions` | `runner scale set API` | The provider adapter against the real scale-set API | Hosted; weekly and non-qualifying runs from `main` use `upstream-observation`, while qualification and branch validation use the reviewed `upstream-contracts` |
| `scheduled-runs` | `issue of a failing schedule` | Nothing about the tree: it says in an issue that a scheduled run failed, as [Scheduled runs](#scheduled-runs) tells | Hosted; after each run of a scheduled workflow on `main` |
| `skeleton` | `the skeleton on` one machine | Nothing about what ships: whether the [skeleton of version 2](../../test/skeleton/README.md) holds on that machine | Hosted, one leg for each of four machines; a person starts it |
| `controller-e2e` | `real assignment, SIGKILL, cache and cleanup (portable)` | The exact controller and capsule candidates running real assignments, including crash adoption, on infrastructure that does not depend on the reference host | Hosted, protected `release-qualification` |
| `controller-e2e` | `real assignment, SIGKILL, cache and cleanup (reference)` | The same workload on the exact release platform | Self-hosted, protected `release-qualification` |
| `qualify-release` | `validate release inputs` | The ref is a protected tag, the images are digest-qualified, and the standalone candidate is the tag it claims | Hosted |
| `qualify-release` | `live contracts on the reference host` | Every live suite, without skips, on the reference host | Self-hosted, protected |
| `qualify-release` | `release-qualification record` | The evidence supports the claim the record makes | Hosted |
| `release` | `validate release tag` | The program built from the commit is the release that the tag names, and the changelog's newest section names the tag being released | Hosted |
| `release` | `capsule candidate`, `controller candidate` | Each platform built on a runner of its own architecture and pushed by digest; the controller also runs there, and the download is the same file as its image | Hosted, one leg per platform, protected `release-candidate` |
| `release` | `capsule index`, `build immutable candidates` | The index serves every platform the run built, and the standalone artifacts exist by checksum | Hosted, protected `release-candidate` |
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

### One command for a computer and for GitHub

In `ci`, the jobs that judge the tree and not an image check it out, install its
Go and give one command, `go tool check`, with what to judge. So a job finds what
the same command finds on a computer.
[The contributor's page](../../CONTRIBUTING.md#development-prerequisites) says how
to run it.

On GitHub each failure is also an annotation on its line of the pull request.
GitHub shows ten for a step, and the tenth says how many more the log has.

The time has three limits, each under the next, so that what hung is named
before the machine is taken away: four minutes for the tests of a package,
seven for the call and ten for the job.

The seven minutes have to hold with no cache and on a slow machine. With `lint`
and `test` in one call, two machines of macOS took 223 seconds and more than 420
for the same tree, and the second was slower from its first step. So on macOS, as
on Linux, each group of `go tool check` has a machine: `lint` and `build` share next
to no work, and together they took 337 seconds on a machine that was not a slow
one. A limit is not raised for a call that has too much in it.

### What is tried again

A command that only brings something from a service outside has three tries, ten
seconds apart: a module, an image, the manifest of an index. A push to the
registry has them too, since it leaves the same whether it is done once or
twice. `go tool check` does this by itself, and a step of a workflow by
`go tool retry COMMAND`, which ends with the code of the last try. Both take the
rule from `check/again`. `docker login` has one try, since the token that it
reads is there once, and an action has those that it gives itself.

Nothing else is tried again. A build, a test or a comparison can fail for a
fault of the tree, and a second try that passes would hide it. So a step that
builds an image first pulls its base, with three tries, and then builds once.
`test/consistency` holds this of the commands that a step writes. It does not
read the scripts that a step calls, and those have one try: the drills build the
controller image with no pull before, and they and the durability suite leave to
`docker run` the images that they start.

### Scheduled runs

Nobody waits for the result of a scheduled run, and GitHub writes only to the
last person who changed the cron line. So `scheduled-runs` keeps one issue for
each workflow that fails on its schedule: the first failure opens it, each
later one adds a comment, and it closes when the workflow passes on `main`, on
its schedule or not. Whoever watches the repository hears of it, which is why
[the settings](repository-settings.md#actions-and-environments) ask for a
maintainer who does.

It is a workflow of its own because it may write issues. No job that runs the
code under test has that permission, and `test/consistency` holds both that and
the list of the workflows it follows: one that gains a schedule and is not on
the list fails the suite.

`qualify-release` also calls `ci`, `contracts-github-actions` and
`controller-e2e` rather than restating them: two definitions of one gate drift,
and the one that decides a release must be the one every change already passed.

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
`test/tree` keeps the exceptions of `.golangci.yml` from growing. They run inside
the suite, which is why none has a step of its own.

`test/tree` compares that list with the one of the commit that a change starts
from. On GitHub that is the first parent of the commit under test, in a pull request
and on `main` alike, so the jobs that run the tests check out two commits. On a
computer it is where the branch left `origin/main`. Where that commit is missing the
test is skipped, and `go tool check` then ends with 3 and not with 0.

## Required checks

Seven job names are required status checks on `main`. `the programs and the generated
files` and the three on macOS are not among them, and `hermetic evidence` asks for
all four:

```text
the Go tree, its tests and its generated files
workflows, scripts and containers
known vulnerabilities
security analysis
dependency changes
controller image
hermetic evidence
```

GitHub matches a required check by its name, and the branch requires strict
status checks with `enforce_admins` on, so a renamed job leaves a required
check that never reports and nobody — including an administrator — can merge
until the setting is edited.

Renaming one is three operations in one sitting, in this order: push the rename
and let the run report the new name, replace the old context with the new one in
a single write to the branch protection, then merge. The API takes a context
that has never reported, so the requirement is switched rather than removed, and
the branch is never without it. What the window costs is that any other open
pull request, still carrying the old name, cannot merge until it picks up the
rename.

Two of these names tell of what their jobs held before: the first has the tests
alone, and the second has all that `go tool check lint` judges and no container.
They stay until the branch asks for one check, so that no pull request waits for
a name that nobody reports.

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

**One act has one name.** The capsule suite, the lifecycle drills and the
durability suite each run in two workflows, and the names have to match; where
they drifted, the pull request that ran them side by side is what found it. A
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
release's — and it is where anything the suite needs true before it starts
belongs, such as clearing the image the Docker suite's pull test depends on
being absent.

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
