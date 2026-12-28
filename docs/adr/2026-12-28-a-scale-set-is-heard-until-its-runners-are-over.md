# A scale set is heard until its runners are over

- Date: 2026-12-28

## Status

Accepted.

## Context

GitHub gives a scale set jobs up to the last number that its session announced, also once nobody
listens to it. A session that announces zero hears nothing, and a raise brings what waited
([A raise of the capacity delivers what waited](2026-12-24-a-raise-delivers-what-waited.md)). A set
opens and closes for reasons that pass, and leads its runners to their end once it is closed
([A scale set closes and serves again](2026-12-27-a-scale-set-closes-and-serves-again.md)).

A set that nobody wants any more may be one that nobody can ask GitHub about: GitHub never made it
or does not have it, its credential is refused, or it left the configuration too.

## Decision

- **Each scale set has a session of its own, and somebody who listens to it alone.** No lock is held
  while GitHub or the state is asked, nor while a line is logged, so a set that hangs holds no other,
  and a stop closes all the sessions at the same time.
- **A closed set keeps its session, at zero, until no runner of it is left.** So does one whose
  profile has no image yet, or can never run on the machine. A controller that finds a set with
  runners which is wanted no more opens a session for it too, to say that zero.
- **Once no runner is left, a set that closes waits for nothing of GitHub.** Its session is closed
  in the time that a stop has, or left as it is, and the set is over. Whoever asked for that has
  GitHub delete the set next, and no job is given to one that is not there.
- **Who listens has one credential and one address.** When the set gets others a session that works
  goes on until it ends, and without one somebody else listens by the new ones at once. The secret is
  looked up at each opening, and every error of a session is told to its credential. So another secret
  needs no other listener, and no set opens a session while GitHub asks its credential to wait.
- **A scale set here is one of GitHub for as long as it serves.** When GitHub does not have it any
  more it retires with its runners, and another one is made beside it with a name of its own. GitHub
  says how many jobs one set has, and a runner held against the number of another set would keep a job
  of that one from getting its own.
- **A set takes the place of another one once it takes jobs:** it has a session, its profile has an
  image, and a runner of that size does on the machine. Until then the set of before goes on with
  the jobs of the labels that both have.
- **That a profile can never run on the machine is said in the row of each of its sets,** with the
  code `config_invalid`. A row has one error, and what whoever keeps the sets has found there stays
  until he takes it away. Each time that the set is served the two are held against each other, so
  a restart with a size that fits takes the error away.

## Consequences

- A set with no image has a session that hears nothing, and its jobs wait at GitHub. The state says
  why in the row of the image, with a code, and not in that of the set: one image may be of several
  profiles, and each profile of several sets. Whoever shows a set shows that beside it.
- A label that goes to a profile which can never run stays with the profile of before for as long as
  that one is in the configuration, and the row of the new set says why.
- GitHub is asked every ten minutes whether it still has a set that is served and takes no jobs.
- A session that could not be closed keeps its set from another one for about a minute.

## Alternatives considered

- **To close the session with the set.** Its last number stays, and GitHub would give jobs to a set
  that starts nobody.
- **To give the row of a set that GitHub lost to the next one.** Each runner would then need to say of
  which set of GitHub it is, and each count to tell them apart.
- **To ask GitHub before a set is over,** by one more opening at the least. A refused credential or a
  silent GitHub would keep the set for ever, and with no runner left there is nothing to protect.
- **To refuse the configuration for a profile that can never run.** The others would not serve
  either, and the same file may be right on a larger machine.
