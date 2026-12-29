# Contributing to Runpool

Runpool is infrastructure software with a host-level trust
boundary. Contributions are welcome, but changes must be reviewable,
reproducible, and supported by evidence proportionate to their risk.

## Development prerequisites

- Go. The gates and the release build with the version in the `go` line of
  `go.mod`, the one place that names it, and the `go` command of any release
  since 1.21 fetches it when the one you have is older;
- Git;
- on Linux, a C compiler such as `gcc`, which Go's race detector asks for there;
- Linux with rootful Docker Engine and Buildx for live container contracts;
- a Docker Engine of Linux containers with Buildx, on any system, for
  `go tool check images` and `go tool check image`;
- `shellcheck` for shell changes. On Linux the check asks for it. Elsewhere it
  says that the scripts are left to GitHub;
- Python with `pip` for changes of a workflow. `go tool check workflow-safety`
  brings by it the program that it runs, into `dist/`, and compares its checksum.

One command judges the tree, and it is the one that GitHub runs:

```bash
go tool check
```

It needs no Docker, and the network only for the modules that are not on the
computer yet. It runs `lint`, `build` and `test`, and each can be asked for alone,
as can one check by its name or some tests:

```bash
go tool check lint
go tool check code sql
go tool check test -run TestName ./internal/runners
go tool check vulnerabilities
go tool check workflow-safety
go tool check images
go run ./tools/build iptables -architecture amd64
go run ./tools/build iptables -architecture arm64
go run ./tools/build image
go tool check image
go tool check capsules -cell NAME
go tool check docker -cell NAME
```

The checks from `vulnerabilities` on run by their name alone, and GitHub runs them for
each change.
`images` builds the two images and compares them with the programs. Its containers
have no network and no privilege, and none is left. The images stay, as
`runpool-check:controller` and `runpool-check:capsule`, and the next call takes the
names. Where no engine of Docker answers it ends with 3.

`image` judges the image of version 2 that `go run ./tools/build image` made: it starts
each program, and makes the image again from a clean checkout. Each of the two builds
starts a BuildKit in a container with every right on the engine, and removes it.

`capsules` runs `test/contract/capsule` with that image. It starts capsules, with every right
too: it holds the helper to what it promises, compares the rules that the `iptables` writes
with those of Ubuntu's, tries from inside a job every way around its gateway, and runs whole
jobs. It also starts Docker again beside a job, moves its volumes to a small disk that a job
fills and adds a network to the machine, so only a machine that GitHub hosts runs it, with
the engine that `NAME` says.

`docker` runs the suites that need a real engine, one after the other, and fails when
one leaves a container, a network or a volume. No test may skip there. The suites make
networks and containers with every right, so it is for a machine that is thrown away
after it. `NAME` says which one, as `go tool check docker` lists them, and on another
one it ends with 2 before it makes anything. A new suite is one line of `waiting`, in
`tools/check/tests.go`.

`go tool check -h` lists the checks. All of them start together and none stops
another, and each failure is told once, with its file and line. The call ends
with 0 when the tree holds, with 1 when it does not, with 2 when it could not
judge, and with 3 when it judged nothing or only a part, as with a pattern
that matches no test. What is left to another call, such as the tests that need
Docker, is named and changes no code.

The command is `tools/check/`, a program of this tree. Beside the standard library it
links the types of the image layout, for `image`. A rule that every change has to pass is a check there, and not a step of a
workflow.

The rules of the Go code are in `.golangci.yml`, and `go tool check code` plants a
fault for each one, in `tools/check/planted.go`, to see it refused: a rule that is added
brings its own. Where code has to break a rule, its line says which one and why:
`//nolint:forbidigo // the first context of the program`. The folders that broke a
rule before it came are listed in that file. The list only gets shorter: a line that
excuses nothing fails, and no change adds one, for a folder, for the tests or for the
whole tree.

It runs on Linux and on macOS. On Windows the product does not compile, since
the store locks its file with a call that Windows does not have, so there
`programs`, `test` and `reference` fail whatever the change is.

`scripts/contracts/sqlite.sh` runs the durability suite on a Linux host of your own.
Five checks need real credentials of GitHub, and a workflow gives them to each: `contract`
and `observations` in `GitHub contract tests`, `answers` in `GitHub answers`, `jobs` in
`GitHub jobs`, and `controller` in `controller-e2e`. No test may skip in any of them. Never
use production credentials or targets for test fixtures.

### What a test is kept for

**A test is kept for what the program does for whoever uses it,** and stands beside the
code that it judges, or in `test/` when it needs an engine, GitHub or a disk of its own.
The programs that check, build and publish the tree have tests of what they do. A test
judges a name, a folder, an import, the words of a page or a workflow only when a user
would lose something without it and nothing else would tell: a secret that is kept as
plain text, tables of a published store that change under their number, a deployment that
ends the controller in the middle of its shutdown.
[The record](docs/adr/2026-12-26-a-test-is-kept-for-what-the-program-does.md) says why.

A tool of `go tool check` tells what it can of the rest. Whoever reviews a change reads the
imports, the names and the pages that it touches, and what a change of a workflow leaves
unread, by [the page of the checks](docs/maintainers/ci.md#what-a-merge-waits-for).

**A line that a test runs is not a line that a test looks at.** So whoever reviews a
change breaks its code in a copy, one promise at a time, and sees that a test fails for
each. He keeps none of it in the tree. What bounds a wait is tested in
`testing/synctest`, where a limit of ten minutes takes no time.

### Where a behaviour is proved

Two rules decide it.

**Logic is proved hermetically.** Anything that is a function of its inputs —
admission arithmetic, the pressure state machine, the egress decision,
configuration validation, the lease machine, the cache planner — is tested in
its own package with no daemon.

**Mechanics are proved live.** `internal/engine/docker`,
`internal/githubactions`, the daemon-facing half of `internal/legacy/capsule`
and the socket-facing half of `internal/legacy/gateway` are thin translations
of an external API. A unit test there asserts the mock, so they are proved by
the suites that run against a real daemon and a real provider instead.

The exception is what a live daemon cannot be asked for. It cannot be told
to be unreachable, to answer with something nobody has a name for, or to
refuse a name that is taken — and those answers decide whether an attempt
is settled or held for a person. `internal/legacy/capsule` holds the daemon
through an interface it declares itself, so those refusals can be asked
for and are proved hermetically. What still needs a daemon:

| Code | Proved by |
| --- | --- |
| Docker adapter, capsule lifecycle, cgroup and envelope enforcement | `go tool check docker` for each change |
| What `internal/engine` promises, by its Docker adapter | `test/contract/engine`, by `go tool check docker` for each change: the cases of `internal/engine/enginetest`, which hold the fake engine too, but for the two that only a real one can fail; and that a controller finds its own container and image however an operator started it, or says why it cannot |
| That one controller of an instance works on a machine | On Linux, `internal/controller` with a socket of the kernel. `test/contract/engine`, by `go tool check docker` for each change: two controllers in containers of their own, one on a state folder and one on its copy |
| What the helper of version 2 promises of a capsule: that a container inside has the limits that it names, that the credential reaches the runner alone, that its Docker takes the settings of its image, and that one that no credential reaches ends by itself, also when Docker starts again beside it | `test/contract/capsule`, by `go tool check capsules` for each change |
| That the `iptables` of the image of version 2 loses no rule | `test/contract/capsule`, by `go tool check capsules` for each change: the Docker of one capsule writes with it and that of another with Ubuntu's, and both programs read both |
| What the gateway of version 2 promises of a job: that it reaches what its policy allows and nothing else, whatever it sends and while the policy changes, and that nothing of the machine answers it | `test/contract/capsule` (`ways_test.go`, `traffic_test.go`), by `go tool check capsules` for each change |
| What `internal/isolation/probe` says of the walls around a job: that what it sends is heard where no wall stands, by each way that it has and over both families, and that it tells the refusal of the gateway from that of anybody else and from a silence | `test/contract/capsule` (`probe_test.go`), by `go tool check capsules` for each change |
| What `internal/isolation` promises: that a machine whose Docker keeps a job in passes its check, by what the kernel has and not by what a test supposes of it, and that nothing of the check stays | `test/contract/capsule` (`machine_test.go`), by `go tool check capsules` for each change |
| What `internal/capsule` promises of a job: that it runs to its end and gives its code, also when another controller takes it up, that it has the variables and the files of its profile, that one that cannot start says why, that nothing of either stays, that the network of the machine is then what it was, that the end of a job is known when Docker starts again beside it, and that what a job does with Docker is tried with no registry, or what it cannot do is told | `test/contract/capsule` (`jobs_test.go`, `restart_test.go`), by `go tool check capsules` for each change |
| That a controller on the network of its machine, with no right there, reaches GitHub, and hears when an address, a route or a rule comes and when a link goes down | `test/contract/capsule` (`news_test.go`), by `go tool check capsules` for each change |
| That a controller starts again on a disk that a job filled, once the job has ended, and removes nothing of one that runs | `test/contract/capsule` (`room_test.go`), by `go tool check capsules` for each change: the state and the volumes of the jobs are on one small disk |
| Egress relay, DNS, firewall, bypass attempts | `internal/legacy/test/contract/capsule` (`bypass_test.go`, `budget_test.go`) |
| Installing a policy into the kernel: `gateway.installPolicy`, `ApplyFirewall`, `ClassifyLegs` | `internal/legacy/test/contract/capsule/bypass_test.go` — these shell out to `iptables-restore` and read the container's own interfaces, so faking them would be simulating the platform rather than isolating a dependency. What is decidable without one — `RenderIPTables`, `Policy.Validate`, `ClassifyPolicy` — is tested hermetically. |
| GitHub Actions adapter, scale sets, sessions, acquisition | `test/contract/githubactions`, by `go tool check contract` each week |
| How that contract starts GitHub's own runner: its user, its rights and its credential | `test/contract/githubactions/runner`, by `go tool check docker` for each change: the runner refuses a credential that cannot be decoded, before it asks anything of GitHub |
| SQLite durability and crash recovery | `internal/legacy/test/contract/sqlite`, by the job `sqlite` for each change |
| Whole-controller recovery, cache reuse, restart | `internal/legacy/test/e2e/controller`, by `go tool check controller` for each release |

When a bug is found in that second group, the fix belongs in a pure
function the first group can reach. The capsule's execution observation is
the worked example: the decision the daemon's own facts support is
`classifySupervisorState`/`classifyContainerState`, tested hermetically,
while only the exec around it needs a container.

## Change design

- Keep provider vocabulary inside its adapter. Core packages use neutral,
  opaque identities, and none of them depends on an adapter.
- A vocabulary that crosses a package boundary is a named type, not a bare
  string. Several of them here spell the same words — a supervisor protocol
  state, an execution observation, an attempt state and a container status all
  have a "running" — and they decide different things. An untyped one compiles
  when it is confused with another, and the confusions that matter are in the
  code that rules on whether a job ran. Review checks this; the compiler is
  what enforces it once the type exists.
- A closed vocabulary starts at a non-empty value, because a state always
  exists: an attempt has one, a lease has one, a resource kind has one. The
  exception is a vocabulary that describes a measurement rather than a state,
  because a measurement can simply not have been taken — and then that member
  is named, equals the zero value so an unassigned variable is already correct,
  and joins the totality list so nothing decides for it by omission. Either way
  the empty literal appears once, in the constant that defines it, and never at
  a call site. An optional string is not a vocabulary and needs no constant.
- Keep responsibilities cohesive. Split a package or component when its
  invariants, dependencies, or lifecycle can be tested independently.
- Comments explain exported contracts, invariants, or non-obvious reasons.
  They do not narrate the next statement or refer to temporary review phases.
- Errors include the failed operation and enough observed context to act.
- Destructive operations preview by default and prove ownership before
  changing Docker or durable state.
- A schema change adds a forward-only migration and updates the schema
  snapshot, sqlc queries, generated code, and tests together. A migration
  that shipped is immutable.

Dependencies are evaluated on maintenance, security history, release cadence,
API stability, transitive cost, and the amount of bespoke code they replace.
Standard-library code is preferred when it is clearer, but avoiding a mature
dependency is not a goal by itself. A program that checks the code is declared in a
module below `tools/` and runs through `go tool -modfile=`, so an update or an alert
of one is not read as one of the product; the project does not add a second language
toolchain for repository linting.

## Pull requests and commits

Open one pull request for one logical change, and fill in the template: what
changes, why, the contracts touched and how it was tested. The text has at most
2,000 characters, and none of the comments of the template. A bug fix comes with a
regression test that fails without the fix.

Say what ran, on which system, and what was not tested. What asks the real GitHub
never runs on a pull request, so give its result there.

A pull request lands as one commit, whose title and text are the title and the
description of the pull request. They are what someone reads while bisecting, long
after the review is gone, so keep them true until the merge. The commits of your
branch do not reach `main`, and need no squash of yours.

Give it an imperative, scoped title, for example
`fix(store): retain ambiguous attempts for review`. Keep generated outputs in
the same pull request as their source.

Do not hide a meaningful design change inside a general cleanup. One that limits
what the code may do later, or that changes a decision, comes with
[its record](docs/adr/README.md).

A change that a user or an operator notices adds its entry to
[CHANGELOG.md](CHANGELOG.md), under *Unreleased*.

Every change runs every job of `CI` and `CodeQL`, the Docker suites included, and so
does a pull request from a fork.
[What a merge waits for](docs/maintainers/ci.md#what-a-merge-waits-for) says how they
are read, and which word of a description is refused.

By participating, you agree to follow the [Code of Conduct](CODE_OF_CONDUCT.md).
Report vulnerabilities privately according to [SECURITY.md](SECURITY.md).
