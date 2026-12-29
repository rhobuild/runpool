# A job asks for a machine by an exact name or by labels

- Date: 2026-12-25

## Status

Accepted. It takes the place of
[A tier's second label is deferred, not refused](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-29-a-tiers-second-label-is-deferred-not-refused.md).

## Context

In 2.0.0 the operator describes each kind of machine as a **profile**, which version 1 calls a tier:
its size, its image, and what its jobs find inside. A workflow chooses one by its `runs-on`, and
changes nothing in it.

One fixed name for each size leaves a workflow with no way to ask for an architecture, a tool or a
size, and makes of each new size and each second machine a change of the workflows.

GitHub gives a job to a scale set that holds all the labels that the job asks for. The tests of
`test/contract/githubactions` saw it at GitHub:

- A set with three labels was offered a job that asked for two of them:
  `TestObservationJobReachesScaleSetWithSupersetLabels`.
- A set with its name and another label was offered a job that asked for the name alone:
  `TestObservationScaleSetWithExtraLabelAnswersToName`.
- Two sets of one runner group may have the same label: `TestObservationScaleSetsMayShareALabel`.

## Decision

| In the configuration | What it is | What it promises |
| --- | --- | --- |
| `profiles[].name` | The exact word | It gets this profile and no other |
| `profiles[].labels` | What is true of this profile: `large`, `java` | Others may have it too |
| `everyProfile.labels` | What is true of the machine: its system, its architecture | The same, on every profile |

- **A job goes to any profile that holds all the labels that it asks for.** `runpool-standard` gets
  one profile, `[java, large]` the one that is both, and `java` alone any that has it.
- **Exactness has one place, the name,** which is always one of the labels of its scale set. Another
  machine can read which word is a name, because the name of the set has it. It cannot read which
  other label was meant to be exact, and would break that promise on the day that it joins.
- **The name of the set is Runpool's own:** `<profile>.<architecture>.<instance>-<number>`. GitHub
  keeps it unique inside a runner group and does not keep the labels so. A second machine therefore
  offers the same labels at the same address, with no group of its own.
- **There is one scale set for each address, runner group and profile,** and never one for each
  combination of labels.
- **The name of a profile belongs to one architecture at an address.** If another machine has it
  there on another one, or as a label, the profile does not serve there. The message gives the two
  ways out: another name, or the word as a label of both.
- **The configuration is refused** when a name stands twice or is also a label, and when a name or a
  label is false of the machine, such as `x64` on an arm64 one, or is a label of GitHub's own
  machines, such as `ubuntu-latest`. GitHub Enterprise Server has no machines of its own, so there
  the last is accepted.
- **A server that drops the labels is refused,** since the set would answer to its own name alone,
  which no workflow writes. GitHub Enterprise Server takes more than one label from 3.18, and up to
  3.20 only once its administrator turns that on,
  [as GitHub's client says](https://github.com/actions/scaleset#github-enterprise-server).
- **What nobody would see is told.** `runpool doctor` names each label that alone gets more than one
  profile, and `runpool doctor --runs-on LABELS URL` says who would get a job. GitHub leaves a job
  that no profile holds in its queue for a day, and tells nobody.
- **Runpool adds no label by itself.** Every word that a workflow may write is in the file.

## Consequences

- A workflow of version 1 keeps its line, but for a word that the configuration refuses.
- A name has to mean the same size and image on two machines of one address. GitHub gives the job to
  either, and nothing compares their files.
- A label is an address and not a lock. Whoever may push to a repository that an entry serves may ask
  for any of its profiles. The runner group says who may ask.

## Alternatives considered

- **A label that belongs to one profile alone,** refused in the file and among machines. It forbids
  `[java, large]`, and `[runpool-standard, arm64]` over two machines, which is what labels are for
  and the form that GitHub documents.
- **A second key for what is true of a machine,** beside the labels. GitHub has one flat list, so it
  would be another name for the same thing.
- **A size written by the workflow,** such as `cpu=6`. A scale set hears only of the jobs whose
  labels it already holds, so a free value reaches nobody.
- **GitHub's own machines when ours are full.** Nothing that `runs-on` can read says that a machine
  is busy, and Runpool cannot change the line of a job. A repository moves by hand, by a variable.
