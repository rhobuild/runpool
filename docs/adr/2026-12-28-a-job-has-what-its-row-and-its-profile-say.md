# A job has what its row and its profile say

- Date: 2026-12-28

## Status

Accepted.

## Context

A runner has its row before its capsule is made. Between the two another image may come into force, or
the controller be killed. What a profile gives to its jobs is in the configuration, which is read once,
when the controller starts. Whether the jobs of a repository keep a cache volume is there too, by the
address of the repository, and GitHub alone says whose address that is now.

## Decision

- **The row of a runner says its image and its size,** by which its place on the machine was counted. Its
  profile says all the rest, as the controller has read it.
- **No controller makes the capsule of a runner that an earlier one left without it.** That runner is taken
  away, and its place and its volume are for the next one.
- **What may fail with nothing done is asked first:** the profile, its files, the image. A cache volume
  comes next, and what the job may reach last, since its gateway is kept up to date from then on.
- **A wrong file of a profile closes the scale sets of that profile and no other.** Whoever serves them
  says why in the row of each, with the code `config_invalid`, as for a size that never fits. A controller
  that reads the file right takes that away.
- **A cache volume is written in the state before the engine makes it,** and is of one runner until that
  one is removed. For the engine it is of no runner, since what is of a runner is removed with him.
- **A cache volume that the engine has for another owner is set aside.** The start that finds it fails, and the
  next one gets another volume, or a new one. That volume stays on the machine as it is, since nothing of
  somebody else is ever removed.
- **Whether the jobs of a scale set get one is of the configuration alone.** It is held against the set by
  the id of the repository, and by its address while GitHub has not said the id, so a set has it also when
  GitHub is silent. By an address that only may be that of the set its jobs get none.
- **When two addresses of the configuration turn out to be one,** as the former name of a repository and the
  one of now, the first says by which credential its sets are served and whether their jobs get a volume. The
  log names both. While GitHub does not say whose the first is, as when it refuses its credential, the other
  one says both, so that the jobs go on.
- **A probe that a scale set starts has the volume that its jobs would have,** or it would not show whether
  they begin. One of no scale set is of no repository, and has none.
- **The kernel counts all the jobs of an instance as one group.** So a machine that is full shares its
  processors between its own programs and the jobs together, and not between them and each job.

## Consequences

- A repository that gets another address in the configuration has jobs without a volume until GitHub says
  which one it is. Its volumes wait, and are given again after that.
- A job that began keeps its image, its size, its limit of time, its variables, its files and its volume when
  the configuration changes, or when its profile leaves it. What it may reach is not kept: its gateway goes by
  [the last policy that it was given](2026-12-28-a-gateway-takes-no-policy-older-than-its-own.md).
- The image of a profile that is closed for a file is still pulled. It is checked for that profile once a
  controller reads the file right, since a probe has the files that a job would have.
- A start gives up after a minute on an engine that gives no answer, and its scale set waits as after any start
  that failed. The place of its runner is free once the engine says that nothing of it is left. Nothing of this
  counts for the image.
- A cache volume that somebody put back by hand, with no labels, serves no job any more, and nobody but him
  removes it.

## Alternatives considered

| Form | Why not |
| --- | --- |
| The size of the profile when the capsule is made | The runners of the machine were counted by their rows, and could take more than there is |
| The next controller makes the capsules that the last one owed | Their profiles may have changed since, and the jobs get other runners as soon as the places are free |
| The volume is made first | A kill between the two leaves one that no row names, and nobody frees its disk |
| A volume by an address that only may be the one of the set | What a job leaves in a volume is there for the next one. A repository that did not ask for that may be open to strangers |
| To ask the engine again for a volume of another owner | The free volume that was used last is given first, so one that is refused each time would keep every job of its repository from starting |
| A profile with a wrong file starts runners that fail | Its jobs would leave the queue of GitHub, where another machine may take them |
| A group of the kernel for each job | Each would get as much of a full machine as all the programs of the system together |
