# The skeleton of version 2

This folder holds the smallest form of Runpool 2.0.0 with every piece in it. It
runs on machines that GitHub hosts, before anything is built on that form. It is
a trial, and nothing of it ships. As the product takes a piece, the piece leaves
this folder, and what is left goes with `.github/workflows/skeleton.yml`.

What goes beside a job is the product's own `cmd/runpool-helper`, built from the
same tree, with its order, its words and their limits. The rest is of this folder.

It has no GitHub in it. A stand-in takes the place of the runner: it has the name of
the runner's listener, gets its orders as the runner gets its credential, starts a
process with the name of the runner's worker, and does fixed steps with the Docker
of its capsule.

## How it runs

A person starts the workflow *skeleton* by hand. Each of its four machines has a
result of its own, and none has a secret. On each one:

1. `skeleton install` puts one exact version of Docker Engine on the machine.
2. `skeleton iptables` builds the static iptables from its sources.
3. `skeleton image` gathers the one image: the controller, the product's helper, the
   gateway, the stand-in and the iptables.
4. `skeleton run` runs the jobs below, each with a controller of its own.
5. `skeleton read` judges the lines that the trial wrote.

| Job | What it is for |
| --- | --- |
| `steps` | GitHub's own image, unchanged, does the fixed steps, while the controller says what the network of the machine lets it do |
| `silent`, `no-order-engine-away` | A capsule that never gets its credential, and one more that Docker leaves meanwhile and finds again, with `live-restore` on |
| `rules-static`, `rules-ubuntu` | The same networks and ports twice: Docker writes their rules once with the static iptables and once with that of Ubuntu |
| One for each way to lose the engine, six in all | Docker is restarted, or killed, five seconds or more after the job began, with `live-restore` off and on. A kill is tried with a controller of each restart policy, `unless-stopped` and `always` |

`run` and `install` refuse a machine that GitHub does not host.

## How it is read

`result.jsonl` has one line for each thing that is asked, and
`test/skeleton/internal/result/lines.go` names them all. A cell passes when each
line is there once and says `yes`, or `told` where a fact is all that is asked. A
line that is missing does not pass. Nor does one that is `not judged`: what had
to work for the answer to mean something did not. `read` ends with 0 when the
cell passes, 1 when something does not hold, 2 when there is nothing to read and
3 when a part was not judged.

The six lines whose names hold `live-restore` are `told`, whatever became of the
controller and of the job, and `not judged` when nobody could say it. Each one
tells, in this order:

1. How the controller came back. Docker has a minute to start it again. One that
   stayed down is started by the trial, so that its job has an end to tell. With
   `live-restore` it runs on, and the line says whether its `docker.sock` is still
   the file that the machine has. If it is not, the trial starts it again.
2. How two containers are that were stopped by hand before Docker went away, one
   with each policy.
3. Whether the job lived, how long Docker was away, how many seconds after that had
   a container inside and a way out, what the controller told, and what was left. A
   job that ended with 143 was asked to end, and one with 137 was killed.

The artifact also keeps, for each job, the journal of the controller and the
logs of its containers, and every text of rules that was compared.

## What the first run has to show

All four cells pass, and these questions have an answer:

| Question | Where the answer is | If it is another |
| --- | --- | --- |
| Can the gateway start from the controller's own image? | `gateway-image`, `gateway-rules` | The controller brings a small image of its own for the gateway |
| Can the controller live on the network of the machine, as root with no capability? | The four lines that begin with `controller-` | One lasting container of the same image reads the networks for it |
| Does Docker write the same rules with the static iptables? | The lines that begin with `rules-` | A second image carries the iptables of its distribution |
| Does the unchanged image of the runner do? | `capsule-ready` | The helper says by name what the image lacks |
| Does `docker run --memory` work inside a capsule? | `memory-limit` | The helper did not give the controllers of its cgroup on |
| What do a restart and a kill of Docker do to a job? | The third part of the six lines whose names hold `live-restore` | No answer is wrong. They decide what an operator is told |
| Which policy brings the controller back after a kill? | The first part of the four lines that begin with `kill-` | With a policy that does not, an operator starts the controller by hand |
| Does a container that was stopped by hand stay so? | The second part of the six | With a policy that starts it, a stop by hand lasts until Docker starts again |
| Does a controller that lived through still reach Docker? | The first part of the three lines that hold `live-restore-on` | It has to be started again to have the new socket |

## What a failure would mean

| What is seen | What is likely | Where to look |
| --- | --- | --- |
| `engine` fails | GitHub changed the machine, or Docker's repository has not that version for it | The step that installs |
| The build of iptables fails before its first step | An author's address and the mirror are both away, or the build image is | The step that builds, which names each address |
| No line but `engine` | The image or the comparison image could not be made | The log of the step that runs |
| `gateway-rules` fails with a rule that is not there | The kernel of the machine lacks a match or a target that a rule needs, or writes it in another way | `gateway.log` of the job, which names the rule |
| `gateway-rules` fails with a time that ended | The gateway did not get its policy, or its network did not come up | `journal.jsonl` and `gateway.log` |
| `capsule-ready` fails | The image lacks something, or the Docker inside did not start: storage, cgroup or firewall | The detail, where the helper says why, and `capsule.log` |
| `controller-hears-changes` alone fails | The kernel's news do not arrive without a capability, so the networks would have to be read again and again | `journal.jsonl` |
| `controller-is-witness` is not judged | A firewall of the machine drops what an open container sends, so silence proves nothing there | The counts of the event `heard` in `journal.jsonl` |
| `controller-is-witness` fails | Something of a job arrived at the machine: the form is wrong, and nothing is built on it | The same |
| `closed-address-refused` fails after some seconds | The gateway refuses with a silence: its answers are limited, or do not come back | The setting `icmp_ratemask` of the gateway |
| `build-other-architecture` alone fails | Docker Hub did not give the emulator, or it did not start. Nothing of the form depends on it | The detail, and `capsule.log` |
| `download`, `build` or `container-network` fail and `docker-answers` holds | Names are not answered, the size of the packets does not fit the way out, or a server answered three times that it cannot | `gateway.log`, the first of them that failed, and `capsule.log`, which has each answer |
| `rules-of-docker-ipv4` or `-ipv6` fails | The two versions write a rule in another way. The detail names each rule: another text of the same meaning is one thing, and another meaning is another | The folder `rules` of the artifact |
| A line that begins with `rule` is not judged | The job that writes the rules ended before it left them, or an iptables ended with another code than 1 for a rule that is not there | `capsule.log` of `rules-static` and `rules-ubuntu` |
| `nothing-left` fails | A network outlived its containers, or a job could not be removed | `journal.jsonl`, event `removed` |
| `nothing-left` is not judged | A controller fell before it told what was left, or no job came to its end | `controller.log` of the job that the detail names |
| `host-state` fails | A rule, a link or a setting outlived the jobs. The detail names each line | The detail itself |
| `host-state` is not judged | The machine did not come to rest in the minute before the jobs, or could not be read | The detail, which names what moved |
| A line that holds `live-restore` is not judged | The job was not well before Docker went, its controller could not be started, or nobody told its end. What was seen before that is told first | `journal.jsonl` and `controller.log` of that job |

`emulators` is told and not judged: a job that is root on the machine, as these
are, changes the list of the kernel that all share.

`host-state` compares two readings of the machine. Before the first one a network
like the one that the gateways leave by is made and removed: a module of the
kernel that it asks for stays loaded, with settings of its own, and both readings
have them. The first one counts once two in a row, two seconds apart, are the same:
the kernel tells up to a second later that the last container of a bridge has gone.

By its sources, a Docker without `live-restore` that was killed finds its
containers alive when it starts, and ends them as `docker stop` does. So one with
the policy `unless-stopped` stays down, as if somebody had stopped it, and one with
`always` is started. The lines that begin with `kill-live-restore-off` show whether
it is so.

## The static iptables

It is one program, linked with musl, libmnl and libnftnl and with nothing else.
`tools/build/iptables/sources.go` names each archive with its
checksum, the key that signed it and its licence. The signatures were verified
when the checksums were written, and the build compares the checksums. It
compiles in one container of a build image that is named by its digest, with no
network and no capability. The program travels with the text of each licence and
with a `NOTICE` that says where the source of each part is.
