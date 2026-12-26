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
  `go tool check images`;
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
go tool check faults
go tool check test -run TestName ./internal/gateway
go tool check vulnerabilities
go tool check workflow-safety
go tool check images
go tool check docker -cell NAME
```

The last four run by their name alone, and GitHub runs them for each change.
`images` builds the two images and compares them with the programs. Its containers
have no network and no privilege, and none is left. The images stay, as
`runpool-check:controller` and `runpool-check:capsule`, and the next call takes the
names. Where no engine of Docker answers it ends with 3.

`docker` runs the suites that need a real engine, one after the other, fails when
one leaves a container, a network or a volume, and then plants the faults that only
an engine shows. No test may skip there. The suites make networks and containers
with every right, so it is for a machine that is thrown away after it. `NAME` says
which one, as `go tool check docker` lists them, and on another one it ends with 2
before it makes anything. A new suite is one line of `waiting`, in `check/tests.go`.

`go tool check -h` lists the checks. All of them start together and none stops
another, and each failure is told once, with its file and line. The call ends
with 0 when the tree holds, with 1 when it does not, with 2 when it could not
judge, and with 3 when it judged nothing or only a part, as with a pattern
that matches no test. What is left to another call, such as the tests that need
Docker, is named and changes no code.

The command is `check/`, a program of this tree that links the standard library
alone. A rule that every change has to pass is a check there, or a test, and
not a step of a workflow.

The rules of the Go code are in `.golangci.yml`, and `go tool check code` plants a
fault for each one, in `check/planted.go`, to see it refused: a rule that is added
brings its own. Where code has to break a rule, its line says which one and why:
`//nolint:forbidigo // the first context of the program`. The folders that broke a
rule before it came are listed in that file. The list only gets shorter: a line that
excuses nothing fails, and so does one that a change adds, for a folder, for the
tests or for the whole tree.

It runs on Linux and on macOS. On Windows the product does not compile, since
the store locks its file with a call that Windows does not have, so there
`programs`, `test`, `faults` and `reference` fail whatever the change is.

Use the scripts under `scripts/contracts/` for live Docker, SQLite and
capsule contracts; the provider contract runs from its own CI workflow
against real credentials. Never use production credentials or targets for
test fixtures.

### Planted faults

A line that a test runs is not a line that a test looks at. So the tests are
judged by what they refuse: `check/faults` lists faults, each one a small
change of the code that would break a promise of the program, with the one test
that has to fail for it. `go tool check test` plants every fault and runs its
test, and fails with the name and the place of each one that passes. The tree
is never touched, and `go tool check faults` runs the list alone.

**A new behaviour lands with its fault, and so does a correction,** whose
fault is what it corrected. An entry names the file, the text that is there,
the text that takes its place and the test. Both texts are inside one function,
and the first is there once: when the code moves, the entry moves with it.

- The test fails by itself. One that waits until the command ends it does not
  refuse the fault. What bounds a wait is tested in `testing/synctest`, where a
  limit of ten minutes takes no time.
- When only one system has the test, the entry names it, as in `System: "linux"`.
  A computer of another system leaves the fault to GitHub, and says so.
- What only a Docker engine shows goes in the second list, `Engine`, which
  `go tool check docker` plants.
- The list is public. A fault that shows how to attack a published version is
  reported as [SECURITY.md](SECURITY.md) says, and goes in the list once its
  correction is out.

### Where a behaviour is proved

Two rules decide it.

**Logic is proved hermetically.** Anything that is a function of its inputs —
admission arithmetic, the pressure state machine, the egress decision,
configuration validation, the lease machine, the cache planner — is tested in
its own package with no daemon.

**Mechanics are proved live.** `internal/engine/docker`,
`internal/githubactions`, the daemon-facing half of
`internal/capsule` and the socket-facing half of `internal/gateway` are
thin translations of an external API. A unit test there asserts the mock,
so they are proved by the suites that run against a real daemon and a real
provider instead.

The exception is what a live daemon cannot be asked for. It cannot be told
to be unreachable, to answer with something nobody has a name for, or to
refuse a name that is taken — and those answers decide whether an attempt
is settled or held for a person. `internal/capsule` holds the daemon
through an interface it declares itself, so those refusals can be asked
for and are proved hermetically. What still needs a daemon:

| Code | Proved by |
| --- | --- |
| Docker adapter, capsule lifecycle, cgroup and envelope enforcement | `go tool check docker` for each change; `scripts/contracts/docker.sh`, `scripts/contracts/capsule.sh` on a host of your own |
| What `internal/engine` promises, by its Docker adapter | `test/suite/engine`, by `go tool check docker` for each change: the cases of `internal/engine/enginetest`, which hold the fake engine too, but for the two that only a real one can fail. No case asks for `Self` |
| Egress relay, DNS, firewall, bypass attempts | `test/contract/capsule` (`bypass_test.go`, `budget_test.go`) |
| Installing a policy into the kernel: `gateway.installPolicy`, `ApplyFirewall`, `ClassifyLegs` | `test/contract/capsule/bypass_test.go` — these shell out to `iptables-restore` and read the container's own interfaces, so faking them would be simulating the platform rather than isolating a dependency. What is decidable without one — `RenderIPTables`, `Policy.Validate`, `ClassifyPolicy` — is tested hermetically. |
| GitHub Actions adapter, scale sets, sessions, acquisition | `scripts/contracts/` provider suites under `test/contract/githubactions` |
| SQLite durability and crash recovery | `scripts/contracts/sqlite.sh` |
| Whole-controller recovery, cache reuse, restart | `test/e2e/controller` |

When a bug is found in that second group, the fix belongs in a pure
function the first group can reach. The capsule's execution observation is
the worked example: the decision the daemon's own facts support is
`classifySupervisorState`/`classifyContainerState`, tested hermetically,
while only the exec around it needs a container.

## Change design

- Keep provider vocabulary inside its adapter. Core packages use neutral,
  opaque identities; the architecture tests enforce dependency direction.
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

Open a focused pull request using the repository template. Describe the
observable change, what the investigation found, the evidence you observed, and
what would notice the behaviour regressing. Bug fixes include a regression test
that fails without the fix.

Paste evidence only where continuous integration cannot reach. A committed test
is the better record everywhere else, and the provider contracts are the one
surface that never runs on a pull request.

A pull request lands as one commit, whose title and text are the title and the
description of the pull request. They are what someone reads while bisecting, long
after the review is gone, so keep them true until the merge. The commits of your
branch do not reach `main`, and need no squash of yours.

Give it an imperative, scoped title, for example
`fix(store): retain ambiguous attempts for review`. Keep generated outputs in
the same pull request as their source.

One logical change in each pull request. Do not hide a meaningful design change
inside a general cleanup.

Every change runs every job of `ci` and `codeql`, the Docker suites included, and so
does a pull request from a fork.
[What a merge waits for](docs/maintainers/ci.md#what-a-merge-waits-for) says how they
are read, and which word of a description is refused.

By participating, you agree to follow the [Code of Conduct](CODE_OF_CONDUCT.md).
Report vulnerabilities privately according to [SECURITY.md](SECURITY.md).
