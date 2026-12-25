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
| `ci` | `the Go tree, its tests and its generated files` | Formatting, vet, static analysis, the raced suite with its coverage floor, the generated persistence layer and CLI reference are current, the module is tidy, the release binaries cross-build, the configuration examples validate, and the locked image digests have not drifted | Hosted; the digest check needs the network |
| `ci` | `workflows, scripts and containers` | Workflows, shell scripts and Dockerfiles lint, and the reference deployment resolves | Hosted; needs a daemon for hadolint and `compose config` |
| `ci` | `known vulnerabilities` | No package in the build has a known vulnerability | Hosted |
| `ci` | `controller image` | The controller image builds, carries no shell, and runs the program that was built before it | Hosted; needs a daemon |
| `ci` | `hermetic evidence` | Every hermetic boundary passed and is represented in the qualification evidence schema | Hosted; uploaded for release qualification |
| `codeql` | `security analysis` | Static security analysis of the built tree | Hosted |
| `integration-docker` | `moby adapter, cache lanes and disk` | The Docker adapter, cache lanes and disk pressure against a real daemon | Hosted daemon; path-filtered on pull requests, on every push to `main`, and weekly |
| `integration-docker` | `outer capsule, JIT and the egress sandbox` | A real capsule, its credential channel and the egress sandbox, leaving no managed object behind | Hosted daemon |
| `integration-docker` | `lifecycle drills` | Install, backup, restore, upgrade and uninstall, end to end | Hosted daemon |
| `integration-docker` | `sqlite durability` | Durability on a named volume, including the disk-full case, across kills | Hosted daemon |
| `contracts-github-actions` | `runner scale set API` | The provider adapter against the real scale-set API | Hosted; weekly and non-qualifying runs from `main` use `upstream-observation`, while qualification and branch validation use the reviewed `upstream-contracts` |
| `scheduled-runs` | `issue of a failing schedule` | Nothing about the tree: it says in an issue that a scheduled run failed, as [Scheduled runs](#scheduled-runs) tells | Hosted; after each run of a scheduled workflow on `main` |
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
one file that may name it — and `test/architecture` holds the import rules. They run inside the
suite, which is why neither has a step of its own.

## Required checks

Seven job names are required status checks on `main`:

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
its domain**: `scripts/verify/coverage.sh`, `scripts/contracts/docker.sh`. Two
levels, always — `test/consistency` globs `scripts/*/*.sh`, and a script at the
top level leaves that check without anything saying so. An imperative name is
reserved for a script another program invokes as a command, which is why
`scripts/qualification/start-jit-runner.sh` keeps its verb.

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

No script calls a second language runtime. Reading the image lock was the
last thing that did, from two of them, and the way out was the one the rule
asks for: the lock is a package both the controller and a gate import
(`internal/imagelock`), and what is asked of it from outside a Go program is
asked of a Go command (`internal/qualification/cmd/image-lock`). A reference
and a digest are parsed by the libraries that define them rather than cut out
of a string, which is not only tidiness — cutting at the leftmost colon
renames `host:5000/img:tag` to `host`.

Where a Go template can answer instead, it does: `docker buildx imagetools
inspect --format` prints the platforms an index serves, so the release and
that gate verify indexes without parsing a manifest at all.
