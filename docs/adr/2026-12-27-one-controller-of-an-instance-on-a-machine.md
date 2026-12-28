# One controller of an instance works on a machine, by a name that the kernel gives

- Date: 2026-12-27

## Status

Accepted.

## Context

What Runpool makes in Docker and at GitHub carries the name of its instance, which
[the state](2026-12-26-the-state-is-one-file-that-grows-by-forms.md) has since it was made. That is
how a controller knows what is its own, and what it may remove. The lock of the state folder keeps a
second controller out of one folder, and says nothing of a copy of it: a volume that was restored
beside the one that serves, a deployment that was cloned with its data, a machine that was moved by
hand. Two controllers that worked at once on such copies would have one instance and two states. Each
would find in Docker containers of its instance that its state does not know, and those are what a
controller removes.

What tells them has to work on a disk that is full, since there a controller
[removes what ended runners left](2026-12-27-a-controller-makes-room-for-its-state.md) before its
state is open.

## Decision

- **A controller takes the name of its instance from the kernel before it removes anything,** and
  has it until it ends. The name is that of a Unix socket with no file, `runpool-controller-` and
  the instance, in the abstract namespace of [`unix(7)`](https://man7.org/linux/man-pages/man7/unix.7.html).
  One program of a network has it, and the kernel takes it back however that program ends. Nobody is
  answered there.
- **Who finds the name taken refuses to start,** lets go of its folder and removes nothing. It does
  not wait: the other one may serve for ever.
- **A controller that is not
  [on the network of its machine](2026-12-26-the-controller-is-on-the-network-of-its-machine.md)
  refuses to start,** before it opens its state. These names belong to a network, so there it would
  have the name and hear of nobody.
- **The name and the kind of the socket never change.** Two versions would each have a name of
  their own, and a stream and a datagram may have the same one.
- **The open state has the name with the folder,** and lets go of the name first, also when a start
  is refused. So whoever comes into the folder finds the name free. A controller closes its state
  after its last call to the engine.
- **On a system that has no such names a controller refuses to start,** and says so.

## Consequences

| Where | What holds |
| --- | --- |
| Docker as a service of the machine | The network of the machine is one, and so are its names |
| Docker Desktop | Its virtual machine is the machine of all its containers, and has one network of its own |
| Docker without root | `host` is one network that this Docker has for all its containers, and so for all its controllers. Runpool [does not support it](2026-12-25-docker-engine-29-is-the-one-engine.md) for other reasons |
| Two Dockers on one machine | The second controller is refused though it would touch no container of the first. The instance also names the scale sets at GitHub, which both would answer |
| Two machines | Nothing is shared, and this rule tells neither of the other. Each has its own containers, and GitHub gives a scale set one session |
| A controller that is replaced | Until the old one ends, the new one is refused, as it is by the lock of the folder. `restart: always` starts it again |
| A program that takes the name | It keeps a controller from starting, and gets nothing else. Only one on the network of the machine can, and [a job is on a closed one](2026-12-25-a-job-has-a-closed-network-and-a-gateway-that-routes.md). `ss -xlp` names it |
| A security profile that denies such sockets | The controller does not start, and says what the system said |

- **Two instances on one machine go on as before:** each has a name of its own.
- **To serve from a copy, the other controller has to stop.** What should be another instance begins
  on an empty folder.
- No run has tried it on Docker Desktop, nor on a Docker without root.

## Alternatives considered

| Form | Why not |
| --- | --- |
| A container, a network or a volume that has the name of the instance | It outlives a controller that was killed, so the next one has to judge whether it is left over. And Docker has to write it, on the disk that is full |
| To count the containers with the label of a controller | Two that start together each see the other, or neither. It says no instance, and to write one there Docker has to make the container again |
| A port of the machine | A number that somebody else may have, which no instance has by itself |
| A lock on a file of the machine | Each controller sees the folders that its container was given, and nothing promises one that is common to two. The socket of Docker, which is, cannot be opened as a file |
| To keep in the state the folder where it was made, and refuse another | A volume that is moved or restored by right is refused too, and a person has to say that it is |
| One controller for each Docker | It needs no name of the instance, but two instances on a machine are of use, as for two owners at GitHub |
| To leave it to GitHub, which gives a scale set one session | It tells only a controller that has asked, and by then it has removed what it did not know |
