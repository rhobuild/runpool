# Repository settings

The repository files define CI behaviour, but GitHub security controls also
require organization and repository settings. Maintainers should apply and
review this baseline before making the repository public.

## Rulesets

Protect `main` with rulesets that:

- require pull requests, resolved conversations, and dismissal of stale
  approvals;
- require the checks `ci-gate` and `codeql`, as
  [What a merge waits for](ci.md#what-a-merge-waits-for) tells;
- land each change through the merge queue;
- require linear history, and block force pushes and branch deletion;
- allow the squash as the only merge method; and
- let nobody bypass them.

A squash makes one commit of a pull request, which GitHub signs. In the settings of
the repository its title and its text are those of the pull request, so what was
reviewed is what `main` keeps. Rebase merging replays commits without signing them.

The queue waits for the checks that a ruleset requires, and for no other. So require
the two checks first, and put the queue in force after them. The workflow of each one
starts on `merge_group`: without it the check would never report in the queue, and
nothing would land.

The commits of a contributor's branch need no signature, since none of them reaches
`main`.

Whether that ruleset also requires an approving review depends on how many
maintainers there are, and the two settings are stated here so neither reads as
an oversight.

**With more than one maintainer**, set `required_approving_review_count` to 1
and require CODEOWNERS approval. Every path already has an owner, and an owner
who did not write the change can answer for it.

**With one maintainer**, set both off. GitHub does not allow anyone to approve
their own pull request — no permission level changes that, including
organization ownership — so a lone maintainer who requires an approving review
can merge only by bypassing the rule. A bypass taken on every merge stops
distinguishing the routine one from the one that should have given somebody
pause, which leaves the branch less protected than an honest setting would.

What holds `main` in that case is everything else: the required checks, and
conversations that must be resolved. CODEOWNERS
still requests review on every pull request and still records who answers for
each path; it simply stops being a lock only one person can close and only that
same person can force.

Raise the setting as soon as the maintainer team gains a second member.

Protect `v*` tags from update and deletion and restrict tag creation to release
maintainers. A release is only as trustworthy as its tag.

Keep immutable releases on. GitHub then lets nobody change the files or the tag of a
release that is published, which is why `tools/publish` publishes it last.

## Actions and environments

- Set the default workflow token to read-only and disable workflows creating
  or approving pull requests.
- Have at least one maintainer watch this repository, its issues included. The
  issue of a [failing run of `main`](ci.md#runs-of-main) is assigned to nobody, so
  it reaches only those who watch.
- When the repository has had no activity for 60 days, GitHub turns off each
  workflow that has a schedule. `CI` and `CodeQL` have one, so then no pull request
  gets the checks that a merge waits for. Turn them on again with
  `gh workflow enable ci.yml` and `gh workflow enable codeql.yml`.
- Allow only GitHub-authored actions and the explicitly reviewed third-party
  actions pinned by full commit SHA in this repository.
- Keep Dependabot enabled, so that a new version of a pinned action or module
  opens a pull request. Do not merge that one: the commit would name the bot as its
  author. Once a week, for each group, a maintainer brings the same update in a
  branch and a pull request of his own, and Dependabot closes its one when the
  versions are on `main`.
- Register no self-hosted runner for this repository. Every job runs on a machine
  that GitHub hosts and throws away after it.
- Protect the environment `contract-tests-approval` and configure a GitHub App
  installed on the fixture organization and limited to the fixture repositories. Grant only
  repository Actions, Contents and Administration plus organization
  Self-hosted runners permissions required by the contracts.
  Store `RUNPOOL_CONTRACT_APP_CLIENT_ID` and `RUNPOOL_CONTRACT_APP_PRIVATE_KEY`
  as Environment secrets, and nothing else. The ID is one because it says whose App
  it is. The suites ask the App where it is installed. It reaches three
  repositories, whose names end in `-a`, `-b` and `-c`, and the first is also the
  repository-scoped contract target. Its default branch has every workflow of
  `test/contract/githubactions/testdata`, and that of the second has
  `organization-cache.yml`.
  The suite finds the repositories with a token that may read their metadata and no
  more. It makes separate repository and organization tokens, each with the
  permissions of its contracts alone, and revokes all of them when it ends; do not
  store a personal access token.

  Create `contract-tests` for the unattended weekly probe. Give it the same
  client ID as `contract-tests-approval`, require no reviewer,
  and allow deployments from the `main` branch only. Disable administrative
  bypass on both environments; while the repository has one maintainer, leave
  self-review enabled on `contract-tests-approval` so its approval remains usable.
  Every run from `main` uses `contract-tests`, and a run from any other branch, as
  one that validates a change before its merge, uses the reviewed environment.

  Give each environment a distinct private key for the same fixture App under
  the `RUNPOOL_CONTRACT_APP_PRIVATE_KEY` secret name. The keys grant the same
  installation scope but rotate and revoke independently; replacing one does
  not interrupt the other. Only the credential owner generates or stores their
  values. The key of `contract-tests` is reachable only from `main`, after the
  branch's required checks and conversation-resolution controls have passed.
  It is not accurate to call that a required human review while the repository
  intentionally requires zero approving reviews from its sole maintainer.

  These contracts never run on a pull request, because they reach protected
  fixtures. So a change to `github.com/actions/scaleset` merges with no test
  against GitHub unless somebody dispatches them: Dependabot keeps that update
  out of the grouped batch, CODEOWNERS holds `go.mod`, and the reviewer runs
  `GitHub contract tests` by hand and links the run before merging.
- Keep the packages `runpool` and `runpool/capsule` public. The repository is
  public; a release whose images nobody can pull is not one.
- Limit the environments `release`, `release-candidate` and
  `release-qualification` to `main`, with a required reviewer in `release` and no
  administrative bypass. No workflow uses them now. Do not delete them: GitHub
  makes an environment again, with no protection, when a workflow names one that
  is not there.

## Security features

Enable the dependency graph, Dependabot alerts and security updates, CodeQL
code scanning, secret scanning with push protection, and private vulnerability
reporting. Retain artifact attestations and package provenance for every
release.

Review collaborators, deploy keys, webhooks, installed Apps, environments,
ruleset bypasses, and organization secrets at least quarterly and after any
maintainer change.
