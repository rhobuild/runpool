# A job asks for a machine by an exact name or by labels

**Status:** accepted
**Date:** 2026-12-25

Replaces [A tier's second label is deferred, not refused](2026-08-29-a-tiers-second-label-is-deferred-not-refused.md).

In 2.0.0 the operator describes each kind of machine as a **profile**, which
1.x calls a tier: its size, its image, and what its jobs find inside. A
workflow chooses one by its `runs-on`, and changes nothing in it.

| In the configuration | What it is | What it promises |
| --- | --- | --- |
| `profiles[].name` | The exact word | It gets this profile and no other |
| `profiles[].labels` | What is true of this profile: `large`, `java`, `team-a` | Other profiles, and other machines, may have it too |
| `everyProfile.labels` | What is true of the whole machine: its system, its architecture, its place | The same, on every profile of the file |

A job goes to any profile that holds all the labels that it asks for. So
`runpool-standard` gets one profile, `[java, large]` the one that is both, and
`java` alone any that has it. A workflow of 1.x keeps its line, but for a word
that *What follows* refuses.

## Why

One fixed name for each size left a workflow with no way to ask for an
architecture, a tool or a size. Each new size, and each second machine, was a
change of the workflows.

The record of 2026-08-29 put a second label off until two things existed: the
name kept beside the labels, and the labels proven disjoint. The first is now
the rule: the name of a profile is always one of the labels of its scale set.
The second is refused. It would forbid `[java, large]`, and
`[runpool-standard, arm64]` over two machines, which is what the labels are
for and the form that GitHub documents.

**So exactness has one place, the name.** From outside, another machine can
read the name of a profile, because it is part of the name of the scale set. It
cannot read which of the other labels was meant to be exact, so a label that
promised it would break the promise on the day that a second machine joins.

## What follows

- **The labels are those of the scale set, and the name of the set is
  Runpool's own:** `<profile>.<architecture>.<instance>-<number>`. GitHub keeps
  the name of a set unique inside a runner group and does not keep its labels
  so. A second machine therefore offers the same labels at the same repository
  or organization, with no group of its own. A name has to mean the same size
  and image in both files: GitHub gives the job to either machine, and nothing
  compares them.
- Runpool makes one scale set for each address, runner group and profile, and
  never one for each combination of labels.
- **The configuration is refused** when a name stands twice or is also a label,
  and when a name or a label is false of the machine, such as `x64` on an arm64
  one, or is a label of GitHub's own machines, such as `ubuntu-latest`. GitHub
  Enterprise Server has no machines of its own, so there the last is accepted.
- **A server that drops the labels is refused.** GitHub Enterprise Server takes
  more than one label from 3.18, and from 3.18 to 3.20 only once its
  administrator turns that on, [as GitHub's client says](https://github.com/actions/scaleset#github-enterprise-server).
  Without it the set answers to its own name alone, which no workflow writes.
- The name of a profile belongs to one architecture at an address. If another
  machine already offers it on another one, the profile does not serve there,
  and the message gives the two ways out: another name, or the word as a label
  of both.
- **Labels that several profiles share are allowed and told.** `runpool doctor`
  names each label that alone gets more than one profile.
- **A list that no profile holds is told before it waits.** GitHub leaves such a
  job in its queue for a day and tells nobody, so
  `runpool doctor --runs-on LABELS URL` says who would get it.
- Runpool adds no label by itself. Every word that a workflow may write is in
  the file.
- A label is an address and not a lock. Whoever may push to a repository that
  an entry serves may ask for any of its profiles. The runner group says who may
  ask.

## What was considered

- **A label that belongs to one profile alone,** refused in the file and among
  machines. It forbids the lists of two labels, and no scale set tells another
  machine which of its labels is such a one.
- **A second key for what is true of a machine,** beside the labels. GitHub has
  one flat list, so the second key would be another name for the same thing.
- **A size written by the workflow,** such as `cpu=6`. A scale set hears only of
  the jobs whose labels it already holds, so a free value reaches nobody.
- **GitHub's own machines when ours are full.** Nothing that `runs-on` can read
  says that a machine is busy, and Runpool cannot change the line of a job. A
  repository moves by hand, with a variable:
  `runs-on: ${{ vars.RUNNER || 'ubuntu-24.04' }}`.

## What is not verified

The tests of `test/contract/githubactions` saw three things at GitHub:

- It offered a set with three labels a job that asked for two of them:
  `TestObservationJobReachesScaleSetWithSupersetLabels`.
- It offered a set with its name and another label a job that asked for the name
  alone, which is the measurement that the record of 2026-08-29 waited for:
  `TestObservationScaleSetWithExtraLabelAnswersToName`.
- It took two sets with one label in one runner group:
  `TestObservationScaleSetsMayShareALabel`.

No job has yet run to its end in any of these ways with Runpool. Each is tried
against GitHub before what rests on it is built:

- If a set with several labels fails, `labels` stays out of the file, the name
  is the only word, and an architecture goes in the name.
- If two sets with one label fail, a set takes the name of its profile. A second
  machine then needs a runner group of its own, or another name at a repository,
  which has no groups.
