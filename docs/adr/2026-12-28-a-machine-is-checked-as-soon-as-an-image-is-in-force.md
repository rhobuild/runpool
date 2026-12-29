# A machine is checked as soon as an image is in force

- Date: 2026-12-28

## Status

Accepted.

## Context

[A machine takes jobs while three causes say so](2026-12-27-a-machine-takes-jobs-while-three-causes-say-so.md),
and the isolation is one of them. What keeps a job in is made by the engine and the kernel of the
machine, and an engine may accept a setting that its network does not hold to. So the controller tries
it with probes that stand in the place of a job.

A check takes the room of a job and some of its time. It has to stand for the jobs that this machine
runs: they are of profiles that reach different networks, and some go to GitHub by a proxy. The engine
may be updated while the controller and the jobs go on.

## Decision

- **No job begins before its machine was checked.** That is once at each start of the controller, as soon as
  a profile has an image in force. It waits for no [check of that image](2026-12-28-an-image-serves-a-profile-once-its-jobs-work-in-it.md),
  and is made also while that one fails on this machine, since the walls are the same for whatever a job has
  inside. While no profile has an image, no job could begin either, so the state shows no failure.
- **It stands for none of a profile whose jobs are known not to work.** That one is told by itself.
- **The check stands in the place of one job, and has to reach what that job needs first:** its server of
  GitHub at its port, or the proxy that the variables of its image and of its profile name for it. They
  are read as GitHub's runner does, which takes no address, no range and no `*.name` in `no_proxy`.
- **That job is one that may reach it.** On a private network the policy of its profile has to open the
  server or the proxy. Of the servers in the order of the file it is of the first that has such a job, and
  there of the smallest profile that goes by itself or, with none, of the smallest that goes by a proxy.
- **When there is no such job, the machine is not checked.** The state says as `isolation_unchecked` what
  is closed to each profile that has an image. That is seen again each minute, and when an image comes.
- **It waits for its room as any probe does,** with no limit, and has five minutes once it began.
- **Its gateways take no later policy.** The check judges what it tries by the policy that it began with.
  The jobs that run follow the networks of the machine meanwhile.
- **What failed closes the machine at once, and is written after,** as every no is. The state has it as
  `isolation_failed`, with each property that does not hold and what was seen.
- **A check that passed is written before it opens the machine.** The state keeps by which ways the
  machine hears no container at all.
- **An error is no verdict.** The state shows it as `isolation_unchecked`, with the profile of the check
  and what it has to reach. When the last verdict is a failure, also one of the last controller, the state
  goes on showing that, and only the log has the error.
- **It is made again after one minute, after five, and then every ten,** until it passes.
- **An engine that becomes another one ends the controller in order.** Each minute it is asked what it
  says of itself and of its machine, such as its identity, its version, its firewall and its memory. When
  any of it is not what the start found, the machine is closed and the controller ends with an error that
  names it. Docker starts it again, and the jobs go on. An engine that does not answer is not another one,
  and one that refuses the version of its API is asked by the version that it has.
- **The memory counts once it is a tenth more or less than at the start.** A virtual machine may give some
  back to its host at any moment, and Docker says how much it has now.

## Consequences

- An engine that makes no container is told of the machine, which takes no jobs, and not of an image alone.
- Each start of the controller costs the machine the time of a check before the next job begins. The jobs
  that run go on.
- On a machine that is full the check waits until jobs end, and no other begins before it.
- An end in order counts on Docker to start the container again. At its start the controller warns in the log
  when the restart policy is another than `always`.
- A profile that is not the one of the check may still have a mistake of its own, such as a proxy that it
  cannot reach. Its jobs show that, and the others serve.
- A server or a proxy that has a name is looked for by the controller, which is on the network of the
  machine. A profile for whose name nobody answers does not count as one that reaches its server.
- While the server or the proxy of the check does not answer, a machine that starts takes no job of
  another server or profile either. So a mistake in the profile of the check holds the others too.
- Until the memory of a machine is a tenth more or less, its jobs are counted with that of the start.

## Alternatives considered

| Form | Why not |
| --- | --- |
| To wait until a job of a profile was seen to work in the image | An engine that makes no container would be told of the image, and nobody would hear that the machine takes no jobs |
| To check with each profile | The walls are the same for all of them, and each check takes room and time from the jobs |
| To ask for an address on the internet that is always there | A machine that reaches only its own server would fail, and one that does not reach it would pass |
| To check again every day | Nothing that a job may do changes the walls. What changes them is the engine, and that starts the check again |
| To write down the new engine and go on | The size of the machine, its swap and the images that passed are of the engine of before. Each would need a way of its own to change while jobs run |
| To let jobs begin while the check cannot be made | Nobody knows then whether one job hears another |
