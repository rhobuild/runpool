# A gateway takes no policy that is older than its own

- Date: 2026-12-28

## Status

Accepted. It takes the place of
[The gateway keeps the count of a job through each policy](2026-12-26-the-gateway-keeps-its-count-through-each-policy.md).

## Context

The gateway of a job forwards what a policy lets through: which ranges the operator denies, which
the job's profile allows and which others are closed. The order of its rules is in
[A job has a closed network of its own, and a gateway that routes](2026-12-25-a-job-has-a-closed-network-and-a-gateway-that-routes.md).
What is closed depends on the networks of the machine, which change while a job runs. So a gateway
takes other policies during its life.

It also limits how many connections a job has open. The kernel keeps that number in the rule that
asks for it
([`xt_connlimit.c`](https://github.com/torvalds/linux/blob/v7.0/net/netfilter/xt_connlimit.c)). A
table that is replaced whole begins it at none, so each policy would give a job the limit again.

A program that the engine starts in the gateway brings each policy. The engine may start it late,
and goes on with it when the controller that asked does not wait any more. So a policy may reach
the kernel after a later one, and open again what that one closed.

## Decision

- **The ranges of the policy are one chain, and a new policy replaces that chain alone,** in one
  step of the kernel. The rest is written once, when the gateway starts, and the count goes on in
  it.
- **A policy always comes whole,** and never as a change of the last one.
- **A policy says when it was asked for,** by the clock of the machine, which all its controllers
  and gateways share. The one with which a gateway starts says 0, so any other is later.
- **The kernel keeps that moment with the rules,** as the name of an empty chain: `ASKED-` and the
  number. A gateway refuses a policy when the one in force is as late or later.
- **The step that brings a policy takes away the chain of the one that it follows.** The kernel
  does a step whole or not at all
  ([`nf_tables_api.c`](https://github.com/torvalds/linux/blob/v7.0/net/netfilter/nf_tables_api.c),
  `nf_tables_abort`), and cannot take away a chain that is not there. So of two programs that read
  the same moment, one alone changes the rules.
- **A moment that is still to come refuses nothing.** The clock was set back since, and a gateway
  that went by it would take no policy until then.
- **All the rules are read back** at the start and after each policy, as the lines that the same
  program writes. The gateway serves, and a policy is in force, once they are equal.
- **A stricter policy cuts the connections that it no longer allows,** since the refusals stand
  before what is open, in both ways.

## Consequences

- One limit holds for the whole life of a job, whatever number of policies it lives through.
- Whoever asks for a policy has no order to keep. The calls for one gateway may overlap, and one
  that failed, or that nobody waited for, is followed by the next at once.
- A policy with the ranges of the one in force is written all the same. With the moment of the
  other left in its place, one that was asked for between the two could still come.
- Once the clock was set back, a moment from before that and one from after it do not say which
  policy is the later one, so an earlier policy that comes late may be taken. The next one that is
  asked for puts it right.
- What a stricter policy cuts is not closed. The kernel of a client does not end an open connection
  for a refusal ([`tcp_ipv4.c`](https://github.com/torvalds/linux/blob/v7.0/net/ipv4/tcp_ipv4.c),
  `tcp_v4_err`), so a client that only reads waits until a limit of its own.
- An address that a stricter policy closes can still say that a packet was too long, while the
  kernel remembers the connection. What the job sends there is refused.
- That the count goes on rests on what the kernel builds anew for a change of rules
  ([`nf_tables_api.c`](https://github.com/torvalds/linux/blob/v7.0/net/netfilter/nf_tables_api.c),
  `nf_tables_commit`). It holds with the `nf_tables` form of `iptables`, which the image has: the
  older form replaces the whole table for any change.

## Alternatives considered

| Form | Why not |
| --- | --- |
| The whole table for each policy | The count begins at none |
| Whoever asks keeps the order | The engine does not tell him the end of a program whose call was cut, and he may have started again meanwhile |
| A lock while a program reads and writes | Two of them do not cross, and neither knows which policy is the later one |
| The moment in a file, or in a remark of a rule | It is read in one step and written in another, and a second program fits in between |
