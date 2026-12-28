# Continuous integration

What each gate proves, where it runs, and the names the workflows use.
[Repository settings](repository-settings.md) holds the half that lives in
GitHub rather than in this tree.

## The gates

Every gate is a job. A gate that needs a real Docker daemon says so, because
that is what decides which machine can run it.

| Workflow | Job | Proves | Runs on |
| --- | --- | --- | --- |
| `CI` | `dependency-review` | No dependency change brings a known-vulnerable or unreviewed module | Hosted, pull requests only |
| `CI` | `test` | `go tool check test`: the shuffled suite with the race detector | Hosted |
| `CI` | `lint` | `go tool check lint`: the rules of the Go code and its form, the workflows and the shell scripts | Hosted |
| `CI` | `build` | `go tool check build`: the programs built for each platform, the configuration examples, tidy modules, and the generated persistence layer and CLI reference | Hosted |
| `CI` | `test-macos (test)`, `test-macos (lint)`, `test-macos (build)` | `go tool check`, as a contributor runs it there, one part on each machine | Hosted, macOS |
| `CI` | `vulnerabilities` | `go tool check vulnerabilities`: no package in the build has a known vulnerability | Hosted |
| `CI` | `workflow-safety` | `go tool check workflow-safety`: no workflow gives a permission, a credential or a script to somebody who should not have it, as [The safety of the workflows](#the-safety-of-the-workflows) tells | Hosted |
| `CI` | `images` | The Dockerfiles lint and the reference deployment resolves. `go tool check images`: the images of the controller and of the capsule build and hold the programs that were compiled before them, and the one of the controller starts and has no other program, so no shell | Hosted; needs a daemon |
| `Image`, which `CI` calls as `image` | `iptables (amd64)`, `iptables (arm64)` | `go run ./tools/build iptables`: the program that writes firewall rules compiles from its pinned sources, asks for no library and has the bytes that its recipe records | Hosted, a machine of each architecture; needs a daemon |
| `Image` | `build (amd64)`, `build (arm64)` | `go run ./tools/build image`: the one image of version 2, for both architectures, is its base with the programs, the `iptables` of the job above and the licence of each part, and nothing else. `go tool check image`: each of its programs starts on that machine, and a clean checkout of the commit gives the same digest | Hosted, a machine of each architecture; needs a daemon |
| `Image` | `capsules`, one for each engine | `go tool check capsules`: `test/contract/capsule` holds with that image, on each engine that Runpool supports. Its helper keeps what it promises of a capsule, with a real Docker inside, and its `iptables` writes the rules that Ubuntu's does for the Docker of a capsule; a job reaches through its gateway what its policy allows and nothing else, whatever it sends, and nothing of the machine answers it; what tries the walls of a job from inside is heard where none stands; whole jobs run from their start to their end in GitHub's runner image, with a download, a service, a build for each architecture and a cache, though no runner of GitHub takes them, and the network of the machine is after them what it was; a job ends as its Docker says when that starts again beside it; a controller with no right on its machine reaches GitHub from there and hears of a network that comes to it; and it starts on a disk that a job filled | Hosted, one leg per machine of `tools/cell` |
| `CI` | `docker` with the name of one machine | `go tool check docker`: on [the exact engine of that name](#the-engines-by-their-exact-version), the Docker adapter, its cache lanes and disk pressure, a real capsule, its credential channel and the egress sandbox; that GitHub's own runner starts as the weekly contract starts it, and reads its credential; and that no test leaves a container, a network or a volume | Hosted, one leg for each name of `tools/cell`, on the engine that it installs |
| `CI` | `lifecycle` | Install, backup, restore, upgrade and uninstall, end to end | Hosted daemon |
| `CI` | `sqlite` | Durability on a named volume, including the disk-full case, across kills; the store of version 2 on a small disk that is filled; and no data race inside the driver in the tests of both, since the hermetic suite compiles the C of the driver without the detector | Hosted daemon |
| `CI` | `ci-gate` | Every other job of `CI` passed, as [What a merge waits for](#what-a-merge-waits-for) tells | Hosted |
| `CodeQL` | `codeql` | Static security analysis of the built tree | Hosted |
| `GitHub contract tests` | `contract-tests` | `go tool check contract`: the provider adapter against the real scale-set API, with no test skipped. Two of GitHub's own runners take the jobs of one contract on the machine's Docker, from the image that `test/contract/capsule` pins, and none stays. `go tool check observations`: [what the product does not ask for](#what-asks-the-real-github) | Hosted; weekly, or when a person starts it. From `main` it uses the environment `contract-tests`, and from any other branch `contract-tests-approval`, which waits for a reviewer |
| `Report failures` | `report` | Nothing about the tree: it says in an issue that a run of `main` failed, as [Runs of `main`](#runs-of-main) tells | Hosted; after each run on `main` of a workflow that it follows |
| `GitHub answers` | `answers` | `go tool check answers`: what Runpool rests on and GitHub does not document, asked of the real one with scale sets and jobs of a test organization, each answer with its figures | Hosted; a person starts it, and says whether it asks as many times as it takes to decide, which lasts 40 to 70 minutes by how soon GitHub makes each run. Two questions are asked only then, and one of them may run up to 40 short jobs on machines of GitHub's own. From `main` it uses the environment `contract-tests`, and from any other branch `contract-tests-approval` |
| `GitHub jobs` | `jobs` with the name of one architecture | `go tool check jobs`: the controller of version 2, in a container as an operator starts one, serves jobs that GitHub sends to a test organization: six that work, two at a time, one that is cancelled, one that goes on through a stop and a kill of the controller, and one of a label that came to its file later. What left the file leaves GitHub, and no job leaves anything on the machine | Hosted, one leg for each architecture; a person starts it. From `main` it uses the environment `contract-tests`, and from any other branch `contract-tests-approval` |
| `controller-e2e` | `real assignment, SIGKILL, cache and cleanup` | `go tool check controller`: the exact controller and capsule candidates running real assignments, including crash adoption | Hosted, protected `release-qualification`; `Release` calls it, and a person may start it for two images that exist |
| `Release` | `validate release tag` | The program built from the commit is the release that the tag names, and the changelog's newest section names the tag being released | Hosted |
| `Release` | `capsule candidate`, `controller candidate` | Each platform built on a runner of its own architecture, pushed once and named from then on by its digest; the controller also runs there, and the download is the same file as its image | Hosted, one leg per platform, protected `release-candidate` |
| `Release` | `capsule index`, `build immutable candidates` | The index serves every platform the run built, and the standalone artifacts exist by checksum | Hosted, protected `release-candidate` |
| `Release` | `gate of every change, on the candidates` | Every job of `CI`, whose jobs `docker` judge [the two images of the release](#the-images-of-a-release) and not those that the tree builds | Hosted |
| `Release` | `controller end to end, on the candidates` | `controller-e2e` holds for the two images of the release, once every engine has judged them | Hosted, protected `release-qualification` |
| `Release` | `statement of the proof` | Each machine of `tools/cell` and the end-to-end workload proved these two images, and no other; nothing is for an architecture that no machine has; `release.json` says so | Hosted |
| `Release` | `attest and publish the candidates` | The tag, the commit, both digests and each standalone artifact are those of the statement, and the promoted digests are read back | Hosted, protected `release`; a tag alone |

`CI` and `CodeQL` run on each pull request, on each change in the merge queue,
on each push to `main`, and weekly on `main`. The weekly run finds what changed
in the machines, in the daemon or in the pinned images when nobody changes the
tree.

The Docker jobs of `CI` have no list of paths. The suites depend on the compiler,
on the modules and on the images as much as on the packages that they test, and a
check that some changes do not get cannot be one that every merge waits for.

A test that needs nothing but the tree stands beside the code that it judges and runs
inside the suite, with no step of its own.
[What a test is kept for](../../CONTRIBUTING.md#what-a-test-is-kept-for) says which ones
there are.

### One command for a computer and for GitHub

In `CI`, the jobs that judge the tree alone check it out, install its Go and give
one command, `go tool check`, with what to judge. The job of the images gives it
too, and `docker` for what needs an engine. So a job finds what the same
command finds on a computer.
[The contributor's page](../../CONTRIBUTING.md#development-prerequisites) says how
to run it.

On GitHub each failure is also an annotation on its line of the pull request.
GitHub shows ten for a step, and the tenth says how many more the log has.
A check that asks the real GitHub shows each line of its tests as it comes, so the
log says what it waits for.

The time has three limits, each under the next, so that what hung is named
before the machine is taken away: four minutes for the tests of a package,
twelve for the call and fifteen for the job. `docker` has eight, fifteen and
twenty-four, since its suites go one after the other: some measure the whole machine.
Its job also has the seven minutes that the installation of the engine may take.
`capsules` has eight, ten and nineteen, since its job installs the engine too and makes
the image. `image` has eight and twelve, since its job makes the image. The drills and
the durability suite have two: ten minutes, which their harness gives them, and fifteen
for the job. A check that asks the real GitHub ends five minutes after its tests have
to, and its job after that. The contract and the observations are two calls of one job,
forty minutes and seventeen. Each makes its own tokens, ends before the hour that they
last, and revokes them.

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
of macOS name the files of those of Linux.

### The safety of the workflows

`actionlint`, in `go tool check lint`, says whether GitHub can run a workflow.
[zizmor](https://docs.zizmor.sh/) says what the workflow gives away when it does,
and `go tool check workflow-safety` runs it over the workflows, over the example that
a reader copies, over the fixture of the end-to-end suite and over `dependabot.yml`.
The job of `CI` has `contents: read` and no secret, so it judges the change of a fork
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
  The list is `tools/check/exposed.go`. The first four are what a workflow leaves open by
  itself, and by the last two the change of a stranger comes in.

A job that may write passes zizmor, since a release needs one. It does not belong in
`CI` or `CodeQL`, which run what a pull request wrote: there only what a scan found may
be written. A job on a machine that GitHub does not host passes it too, and belongs in
no workflow. Whoever reviews a change of `CI` or `CodeQL` looks at both.

A release takes no cache, by `cache-mode: none` in `release.yml`. GitHub then gives
none to the workflows that it calls either.

### What is tried again

A command that only brings something from a service outside has three tries, ten
seconds apart: a module, an image, the manifest of an index. A push to the
registry has them too, since it leaves the same whether it is done once or
twice. `go tool check` does this by itself, and so do `go run ./tools/build iptables`,
`go run ./tools/build sources`, `go run ./tools/build image`, `tools/cell/install`,
`tools/statement`, the test that pulls an image inside a capsule, the one that asks GitHub
as a controller would and the contract that starts GitHub's runner. A step of a workflow
does it by `go tool retry COMMAND`, which ends with the code of the last try. All take the
rule from `tools/again`. `docker login` has one try, since the token that it reads is there
once, and an action has those that it gives itself.

The image of `test/contract/capsule` installs two packages of Ubuntu, and there `apt-get`
tries each download again by itself. Two of its bases are one image, for two
architectures. The store `overlay2` refuses a digest that it has for another one, so only
the first is pulled before. BuildKit brings the other during the build, and tries again by
itself.

Nothing else is tried again. A build, a test or a comparison can fail for a
fault of the tree, and a second try that passes would hide it. So a step that
builds an image first pulls its bases, with three tries each, and then builds once. A
test of `tools/check` holds that an image has its base before its build. The scripts that a
step calls have one try: the drills build the controller image with no pull before, and
they and the durability suite leave to `docker run` the images that they start.

### The engines by their exact version

A machine of GitHub has the engine that GitHub chose for it, and it changes with no
change here. So each job `docker` and `capsules` installs its own first, from Docker's
repository of packages. The name of the job has five words: the version of the engine,
where it keeps its images, what isolates a container, the Ubuntu and the architecture.
The program then asks the engine what it is, and fails the job when a word of the name
is not true. It ends with 1 for that, and with 2 when it could not tell.

[The support matrix](../reference/support-matrix.md#where-a-release-is-proved) has the
table of these machines. The whole job `docker` of one took between 2.3 and 3.6 minutes
in the three first runs that had every suite on each of them, on 26 December 2026: a
pull request, the queue and `main`.

- **`tools/cell` has the names.** The oldest engine there is the oldest one that
  Runpool supports, and a test holds it.
- **To move an engine,** change its version there, in the matrices of `ci.yml` and
  `image.yml`, and in the table of the support matrix. A release ends when a machine of
  `tools/cell` left no proof, and nothing tells when `image.yml` lacks one. The version of
  `containerd.io` is in `tools/cell/install`, and it moves with the newest engine. The
  store of images and the folder of the data are settings that the program writes whole,
  so nothing which GitHub set has a part in them.
- **The packages are named by their exact version,** and apt accepts them by the key
  of Docker, whose checksum is in the program. If Docker changes its key, each of
  these jobs fails and says which one came.
- **A machine with no swap gets half a gigabyte.** One suite fills the swap of a job,
  and GitHub does not say which of its machines have any. The log of the step shows
  the commands when it was so.
- **It runs on a machine that GitHub hosts, and on no other,** since it takes the place
  of the Docker that is there. On a computer it changes nothing and ends with 2.

### The images of a release

In a change, the suites start the capsule that the tree builds. A release publishes
other bytes: two images that a job built before and a registry holds. So `Release`
calls `CI` with their digests and the version, and each of the machines judges those:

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

When all of it held, and only then, the job leaves `engine.json`: the images, the commit,
the checksum of the controller's program in its image, and what the engine says of itself.
It does so for each change too, with no image in it, so what a release needs is not tried
there for the first time.

**`controller-e2e` comes next, with jobs that GitHub sends.** Its environment waits for a
reviewer, and he is asked once the six machines have judged what he would let use the
fixture. It installs no engine: it has the one that GitHub gave the machine, and its own
`engine.json` says which.

**`tools/statement` reads the seven and writes `release.json`,** which goes with the
release: the commit, both images, the engine of each proof and the checksum of each
standalone artifact. The two SBOMs are read from the images once they are published, so
their attestations speak for them, and not this file.
It ends with an error when a proof is missing, is of another machine or is of other images.
It ends so too when a standalone program is not the one that the machines found in the
image, and when an image or a program is for an architecture that no machine has.

**The publication reads that statement again,** in a job that waits for the approval of the
environment `release`. `tools/statement -verify` compares it with the tag, the commit, both
digests and the files that the job has, before anything is published. So a proof that is
missing stops the release there too, whatever the order of the jobs is. The job builds
nothing: it copies the two images by digest and takes the binaries that the run already
has. Whoever reviews a change of `release.yml` looks that nothing is published before that
step has ended well.

`release.json` also says with which GitHub the calls of the product were tried. `real`
is the last run of `GitHub contract tests` on `main` that ended, whatever it found:
it is no condition. `simulated` is the folder of the suite that each change runs against
the simulated GitHub.

**A person who starts `Release` by hand from `main` rehearses this.** The run builds the
candidates under a version that no release has, and goes as far as the statement. It has
no publication, so two things are seen only with a tag: the draft with its files, and the
version of a real tag.

**One run at a time uses the fixture of `controller-e2e`,** since each one clears what the
others left in its package. A tag waits for a run that a person started before it, also
while that one waits for its reviewer, so approve it or cancel it before a tag. GitHub
keeps up to a hundred of them in the queue (`queue: max`), so none cancels another.

### What asks the real GitHub

Three workflows ask it beside `controller-e2e`, and none of them is a gate of a release.
`GitHub answers` and `GitHub contract tests` judge GitHub and not the images, and
`GitHub jobs` judges the controller of version 2, whose image `Release` does not publish.
A person starts `GitHub answers` and `GitHub jobs`. `GitHub contract tests` finds drift
each week, and `release.json` says how its last run on `main` ended. Who needs the live
contracts of a branch before its merge starts it from that branch.

Once its contracts hold, it runs the observations: the tests with the tag
`github_observation`, of upstream behavior for capabilities that the product does not
expose. A change there must prompt investigation. In both, a value that is missing or a
test that did not run is no pass. `test/contract/githubactions/target` reads the values,
and names every one that lacks. It finds the repositories through the App.

What the contracts saw of GitHub is kept with the run, as `upstream-evidence`. It is for
anybody to read, as the log is, so the suite writes no file that has a credential, and
neither of the two says which organization or repository it saw: they say `(organization)`,
`(repository a)` and `(repository b)`. No test has to see to that. The contracts run in a
program of their own, and `test/contract/githubactions/door` changes all that it writes
before it comes out.

Its runs share a fixture as those of `controller-e2e` do, and wait in the same way.

### Runs of `main`

Each run of `main` has a group of its own, so a change that lands does not cancel
the run of the one before it, and each commit is judged. The runs do not wait for
each other either.

Nobody waits for the result of a run of `main`, whether a schedule or a landed
change started it, and GitHub writes to one person at most. So `Report failures`
keeps one issue for each workflow that fails there: the first failure opens it,
each later one adds a comment, and it closes when the workflow passes on `main`.
A run that ends after a newer one of its workflow changes nothing, since the newer
one says how `main` stands. Whoever watches the repository hears of the issue,
which is why [the settings](repository-settings.md#actions-and-environments) ask
for a maintainer who does.

It is a workflow of its own because it may write issues, and no job that runs the
code under test has that permission. It has the list of the workflows that it
follows, and one more that `main` starts by itself goes there too.

A release calls `CI` and `controller-e2e`, each of them once, rather than restating them:
two definitions of one gate drift. The group of `CI` has the number of its run, so a
second call in one run would share it with the first.

## What a merge waits for

A merge waits for two checks, which GitHub matches by the name of the job:

- **`ci-gate`,** the last job of `CI`. It needs every other job of that file,
  always runs, and fails when one of them failed, was cancelled or was skipped. It
  names each one. Only `dependency-review` may be skipped, and only outside a
  pull request, since it judges what a change adds.
- **`codeql`,** the job of `CodeQL`, a workflow of its own.

When one of the two loses its name, its check never reports, and nobody can merge, an
administrator included.

GitHub takes a job that was skipped for one that passed, and it skips a job when
one that it needs fails. So a job that failed, with no gate that reads its
result, could leave a green check behind. `tools/gate` reads the results of
the jobs that `ci-gate` needs, so a new job of `CI` goes in its `needs`, and a new
workflow does not start on a pull request. Whoever reviews a change of `CI` or
`CodeQL` looks that it leaves no result unread. These would: a job that the gate does
not need, a gate, another job or a step that a condition may skip,
`continue-on-error`, an event that does not start both workflows or starts them for
some paths alone, and a run that another one may cancel. No job there names a secret,
so a pull request from a fork runs every one.

### The merge queue

A change lands through the queue. GitHub joins the change with the newest `main` and
with the changes that wait ahead of it, starts `CI` and `CodeQL` on the result by
the event `merge_group`, and lands what they judged. So two changes that pass alone
and break each other do not land together.

- The queue takes a check that gives no answer in 30 minutes for one that failed.
  So no job may take that long with those that it needs, by their own limits.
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

**A workflow has the words of its file for a title,** with a capital, and `CI` for `ci.yml`.

**A job is named for what it does, or for the tool that does it all.** Its id is that name,
short and in lowercase, so it has no `name:`. One that runs several times has its values
after the id, as `docker (NAME)`.

Some do not follow this yet: `controller-e2e` has the name of its file for a title, and its
job, as those of `release.yml`, has a sentence.

**A step is named as an imperative, in Sentence case, with its article, for the
one act it performs.** `Verify the module is tidy`, not `Module tidy check`;
`Verify the image runs`, not `The image must run`. A check uses `Verify` unless
the tool's own word is the act, as in `Lint the workflows`.

**One act has one name.** A step that several workflows have, such as the one that
sets up Go, has the same name in each. A step that does two things gets two names,
which is why closing the registry session is its own step rather than a clause
inside a cleanup check.

**A script is named for its subject, under a directory named for its verb or
its domain**: `scripts/drills/lifecycle.sh`, `scripts/contracts/sqlite.sh`. Two
levels, always.

**A pair of scripts splits by machine.** The driver you run from your own
machine lives under `scripts/`; the half it ships to the host under test lives
beside its suite under `internal/legacy/test/`, named `remote-harness.sh`.

In a gate there is no ship: the runner *is* the host under test, so the workflow
cross-compiles the suite and runs that same harness directly. That is what keeps
one suite from having two spellings, the driver's and the workflow's. The suites of
`go tool check docker` need no harness: a test makes true by itself what it needs.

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
