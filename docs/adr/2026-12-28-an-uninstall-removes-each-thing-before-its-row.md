# An uninstall removes each thing before its row, and the state last

- Date: 2026-12-28

## Status

Accepted.

## Context

An uninstall [takes the place of the controller](2026-12-28-a-command-takes-the-place-of-the-controller.md),
checks that nothing keeps the instance, and then removes it. The check cannot promise the removal: a
container may refuse to go, GitHub may stop answering, and the command may be killed at any point. A
controller that fails tries again later, and after an uninstall none comes. The labels of a container,
a network and a volume say whose they are. An image has none, and of a scale set only its name says it,
so when the state has lost one of these no program finds it again.

## Decision

- **Each thing goes first, and what the state says of it after.** So whatever is still there is
  written down, and the same command goes on from wherever another one failed or was killed. It finds
  that some of it is gone already, which is no failure.
- **What fails is named, and keeps no other thing.** The command ends with 1 then. An engine or a
  state that gives no answer in its time ends it there, since the next steps would fail like that one.
- **A job ends only by the word for it.** GitHub lets go of each runner first, and gives it no job
  after that. One that it does not let go, for whatever reason, may have a job, and ends the command
  while its capsule runs. Then each capsule is heard for five seconds more, and goes as soon as it was
  silent for them, all beside each other. A job that began since the check ends the command. With
  `--stop-jobs` every runner is stopped before that, so none begins.
- **GitHub is asked again for five minutes** when it counts a job whose runner has ended, or was
  stopped by that word, and when it asks to wait: for as long as it asks, nothing is asked by that
  credential. After the five minutes, or at once when it asks for more, the runner or the scale set is
  named, and the machine is cleaned all the same.
- **The machine is cleaned by the labels,** also of what no row names. What has the label of the
  instance and no part of it was made by somebody else: it is named, stays, and fails nothing. What a
  check of the machine left that was killed goes too.
- **A scale set goes once GitHub has none of its runners and the machine neither.** Whatever keeps it
  is named, also a thing of a runner that came after the machine was cleaned.
- **An image goes by the rule of the controller:** one that the machine had before, or that somebody
  has named since, stays. So do all of them, and the command says so, when the state is of another
  engine, as one that was restored on another machine: nobody knows who brought those that this one
  has. One that a container of somebody else needs is named, stays, and fails nothing, since no later
  command could do more. One that is not there is looked for again a minute after the controller was
  gone, before its row goes: the engine may go on with a pull that was left.
- **The state goes last,** and only when nothing failed and the engine, asked anew, has nothing of the
  instance. What a killed controller had asked for may come late.
- **A damaged state takes no change** before it goes, and its instance is removed with the scale sets
  left at GitHub.

## Consequences

- An instance that is half removed serves nothing, and its state is whole. A controller may start on it
  again, and makes anew what is missing.
- With the scale sets left at GitHub nobody asks it about the runners, since that needs the credential
  that the operator may have lost. A job that begins between the last hearing and the removal of its
  container ends with it then, and the command says so before. That is the time of one removal,
  however many runners there are.
- Where GitHub does not let go of a runner that waits, nothing goes until it does, or until somebody
  says `--stop-jobs` or `--scale-sets keep`.
- GitHub keeps a scale set while it counts a runner of it. The same command removes both later.
- The command may take as long as all the removals together: but for the capsules they go one after
  another. Each has a limit, and the whole has none, since a cut in the middle helps nobody.

## Alternatives considered

| Form | Why not |
| --- | --- |
| The row first, and the thing after | A kill between the two leaves an image or a scale set that nobody knows |
| To end at the first failure | One container that does not go would keep all the others there, each time |
| To hear all the capsules first, and remove them after | The last ones would go long after they were heard, and may have a job by then |
| To clean the machine also of a runner that GitHub keeps | Its capsule may not know of the job yet, and nobody gave the word to end it |
| To delete the scale sets first | GitHub would forget the runners with their jobs, and nothing would say that they had one |
| To delete the state once the rows are gone, and not ask the engine | What comes late would stay with no owner |
| To try again inside the command until all is gone | What needs a person is told late, and the same command does it as well |
