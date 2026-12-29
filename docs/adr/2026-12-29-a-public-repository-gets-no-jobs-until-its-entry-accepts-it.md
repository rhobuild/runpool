# A public repository gets no jobs until its entry accepts it

- Date: 2026-12-29

## Status

Accepted.

## Context

Anybody may open a pull request from a fork of a public repository, and the workflow in it chooses its own
`runs-on`. So where a machine serves such a repository a stranger says what runs on it. GitHub
[advises](https://docs.github.com/en/actions/reference/security/secure-use) almost never to use runners of
one's own there. A repository changes its visibility at any time, and who changes it may not know of the
machine.

GitHub says of a repository whether it is public, and of each runner group of an organization or an enterprise
whether it lets in public repositories. Both come in the answers by which the controller finds its scale sets,
as it starts and each hour.

## Decision

- **An entry of `targets` is refused while its repository is public, or its runner group lets in public
  repositories,** unless it has `unsafePublicRepositories: true`. A group is judged by what it lets in, also
  while the organization has no public repository: one that comes later would be let in with nothing said.
- **A refused entry gets no jobs.** GitHub is asked to make no scale set for it. One that is there is closed, as
  in [A scale set closes and serves again](2026-12-27-a-scale-set-closes-and-serves-again.md): it announces no
  room and starts no runner, a job that runs goes on to its end, and the set stays at GitHub for when it opens.
- **GitHub is asked with the questions that there are,** at the start and each hour, and no more often for this.
  Both changes are seen then: a repository that becomes public closes, and one that is private again opens. Of a
  refused scale set it is not asked every ten minutes, as it is of any other that is served and takes no jobs.
- **A controller that starts opens no scale set before it has asked about its address,** since the repository may
  have become public while none ran. It waits for the first answer about that address, or for the first failure.
  A server that twice gives no answer holds back those of no other address.
- **An answer that does not come changes nothing.** What served goes on, and what was refused stays so, also over
  a restart: the row of each scale set keeps what GitHub last said of its group. Only the configuration changes
  that at once. An entry that accepts public repositories no more closes with no answer of GitHub, and one that
  accepts them now opens.
- **The code `public_repository` tells it,** in the row of a scale set that is there, which stays `serving` as it
  does with any error, and otherwise among the targets that no set serves. It is told
  [once for each repository or runner group](2026-12-28-what-needs-a-person-is-judged-from-the-state.md). It
  comes before a GitHub that gives no answer, and a refused credential comes before it. Of an address with no
  scale set a controller that starts knows nothing before GitHub answers, and tells that it does not.
- **`doctor` asks GitHub the same and names each refused entry** as one that keeps a controller from serving.

## Consequences

- For up to an hour after a repository becomes public its jobs are taken, and for longer while GitHub does not
  answer. A runner that waits for a job as its set closes may still get one, until GitHub lets it go, which it is
  asked after two minutes. Whoever makes a repository public takes its entry out first.
- At a start the addresses are asked one after the other, so the last of many opens later than the first: by each
  question that they take, and by up to half a minute for each one that fails.
- The jobs of a refused entry wait at GitHub, which ends each after 24 hours. The next start of the controller
  opens an entry sooner than the hour does.
- A scale set whose runner group no entry names any more is refused by its group alone, until another set takes
  its place or it is taken away. One whose group GitHub does not have any more is judged by the default group.
- When two addresses are of one repository and ask for the same scale set, the entry of the first says whether it is
  accepted, as it says the credential.
- With `unsafePublicRepositories: true` an entry has no cache volume, which the configuration refuses there.

## Alternatives considered

| Form | Why not |
| --- | --- |
| To take the scale set away from GitHub | Another one would be made each time that the entry opens, and would know nothing of the failures of the first |
| To end the jobs that run | They may be of a person of the repository, and what a stranger could do was done as the job began |
| To ask for each repository of a runner group whether it is public | Many more questions, and a repository made public between two of them is served |
| To refuse each job by its repository | The runner is the one of the group that GitHub chose, and the job is on the machine once its repository is known |
| To ask GitHub more often | The limit of its API is one for all the addresses of a credential, and no interval is short enough for a job that comes at once |
| To close every entry when GitHub does not answer | A short trouble of GitHub would stop the jobs of every machine |
| To serve at the start by what the last controller knew | A repository made public while none ran would have its jobs begin in the first seconds |
