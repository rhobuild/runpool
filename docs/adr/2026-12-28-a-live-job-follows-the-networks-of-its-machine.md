# A live job follows the networks of its machine

- Date: 2026-12-28

## Status

Accepted.

## Context

[The networks of the machine are closed to jobs](2026-12-27-one-option-opens-private-networks-and-never-the-machine.md),
but for what the operator opens. A job may run for hours, and meanwhile the machine joins a VPN, moves
to another office, or its container engine makes a network. The gateway of the job goes by
[a policy that comes whole, and that a later one replaces](2026-12-28-a-gateway-takes-no-policy-older-than-its-own.md).

Three answers make the list: what the kernel names, the ranges of the engine, and the network by which
the gateways lead out. Both the kernel and the engine tell when something changes. Such news may be
lost, and nobody tells what changed while nobody listened. Each answer may also fail, and a gateway may
hang, refuse, or be of another version than the controller. The disk of the state may be full, or hang:
a change of the state waits for its disk as long as that takes, whatever limit it was given.

## Decision

### The list

- **The networks are read at each piece of news and each minute without any,** and at most once a
  second. One loop reads, so an older list never comes after a newer one.
- **A list that cannot be whole is not known:** when one of the three fails, when it has no range, or
  when the engine does not name the network of the gateways among its own. Neither is one that no gateway
  takes: a policy has at most 1 MiB, which is some 50,000 ranges. Then it is read again after five seconds.
- **While the list is not known no job starts.** That is the no of the networks among
  [the causes that keep jobs away](2026-12-27-a-machine-takes-jobs-while-three-causes-say-so.md), said at
  the first reading that fails. Its yes holds for three minutes. A list that is older than that is not
  known for the live jobs either.

### The live jobs

- **A gateway is given its policy when it is not known to go by an equal one.** Known is what its job
  began with, and what it said that it took. After a call that failed either may hold, and after a
  restart of the controller nobody knows, so each gateway is given its policy once.
- **A runner says to who keeps the policies that it begins, and gets the rules by the same call.** So
  the one that begins while the list changes is found with the older rules, and gets the later ones as
  soon as it has a gateway.
- **Each gateway is told by itself, one call after the other.** One that hangs holds no other and no
  start. What changed while it was told comes in one policy after that, and the lists in between are
  passed over.
- **A gateway that has been without the networks of its machine for ten minutes ends,** whether the
  list is not known or the gateway does not take it. Its job goes on with no network. The ten minutes
  begin with the first reading that failed, or that found the networks which it has not taken.
- **A list that a gateway was not given yet has 30 seconds at least,** also when less is left. Once the
  ten minutes are over that is one try, and no list after it gets another.
- **A gateway that did not take a list is asked again after one second, then two, up to a minute.** A new
  list waits for that too, so that a flood of lists is no flood of programs.
- **A gateway that takes another form of the policy is asked once,** and ends by the same time.
- **A job whose profile is not in the file any more ends its work with no private network,** also under
  `unsafePrivateNetworks`, since nobody allows it one.
- **A gateway that does not take the networks keeps no other job from starting.** The list is known, and
  whoever begins by it is kept out of all that is in it.

### After a restart

- **The ten minutes go on over a restart,** from the moment that the row of the runner has. A row that has
  none counts from the last heartbeat of the reading, since the state may have taken no word after it. So
  the time in which no controller ran counts too.
- **Each new controller gives a gateway 30 seconds at least,** since the list may be there now.

### The clock

- **A controller counts by a clock that nobody sets.** Two moments are of the clock of the machine. One is
  that of a policy, by which a gateway knows the later of two. The other is the one from which the ten
  minutes go on over a restart.
- **After a call that was lost a policy is given again each minute while the clock is behind that call,**
  since the lost one could still come over it. The clock is looked at each minute, so one that is set back
  after the gateway took a later policy counts too. That ends after ten minutes, when no program of that
  call can run any more.

### What the state has

- **One loop writes to the state, and nothing else here waits for it.** So a disk that hangs or is full
  holds back no reading, and no gateway that is told or ended.
- **The row of a runner says why its gateway is without the networks, and since when.** Once the gateway
  is gone it says that the job goes on with no network, and why. One that ended by itself is noticed when
  the next policy for it comes. No later controller asks for a gateway that is gone.
- **The heartbeat of the reading is written with the first reading that comes a minute after the last
  one,** in one change with the rows, so two of them are less than two minutes apart. In it the row of each
  gateway that is without the networks says so, also while it is being told.
- **The networks of the machine are written once every live gateway goes by them,** without those of the
  engine: when they change, and else with the heartbeat. So their moment is the last at which that was so. A
  job reaches of them what its profile or `unsafePrivateNetworks` opens to it.
- **Neither is written while the state does not say which runners live,** since nobody knows then whether a
  gateway is behind.

## Consequences

- A job reaches a network that has just come for about a second, or for a minute when the news of it was
  lost. When its gateway does not take it, that is ten minutes and a half at most after the reading that
  found it, while one controller runs and the engine answers.
- Where private networks are open, or an allowance has the ranges of the engine in it, each network of
  the engine that comes or goes changes the policy of every live job. Each job has a network, so each
  start and each end runs a program in every gateway: some 200 for twenty jobs that begin one after the
  other, and none where private networks are closed.
- A controller that begins after more than ten minutes, while the list cannot be read, leaves the live jobs
  with no network 30 seconds later. After a shorter time a job may have less than the ten by the age of the
  heartbeat: two minutes at most, unless the state had taken nothing for longer.
- A clock that was set back gives a gateway up to ten minutes more after the next restart, and one that was
  set forward ends it earlier. A controller that never runs for 30 seconds ends no gateway.
- A job whose gateway takes another form of the policy loses its network. So whoever makes a second form
  has the controller give the first one too, for as long as a gateway that takes it may live.
- When the state cannot be read as a controller begins, nobody follows the gateways of the one before
  until it can. Those of its own jobs are followed.
- A gateway that cannot be ended either, as while the engine does not answer, goes on with the policy
  that it has. It is asked again each five seconds.
- A list that is short and well formed is not noticed until the next reading.
- When a controller ends with a call that was lost, and the clock is set back in the ten minutes after
  it, the policy of that call may come over the one of the next controller until the networks change again.

## Alternatives considered

| Form | Why not |
| --- | --- |
| The news alone | One that is lost leaves a network open for as long as the job runs |
| To give every gateway its policy at each reading | A program in each gateway each minute, for nothing |
| One loop that tells the gateways in turn | One that hangs has three minutes to answer, and nineteen wait behind it |
| To write to the state between two readings | A disk that hangs would leave each new network open to every live job |
| To begin the ten minutes again with each controller | One that begins again every nine minutes would never end a gateway |
| To count after a restart from the moment of the networks | One gateway that is behind would take its time from every other |
| To cut a call when a newer list comes | While the networks change every few seconds, a slow gateway would never take one |
| To end a gateway at its first failure | The job loses its network for an engine that was away for a second |
| To close the machine while a gateway does not take the networks | One job could keep every other from this machine for ten minutes, and would be no safer for it |
| To end the job too | Its work may need no network any more, and its time and its operator end it already |
