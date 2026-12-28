# The gateway keeps the count of a job through each policy

- Date: 2026-12-26

## Status

Superseded by
[A gateway takes no policy that is older than its own](2026-12-28-a-gateway-takes-no-policy-older-than-its-own.md).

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

## Decision

- **The ranges of the policy are one chain, and a new policy replaces that chain alone,** in one
  step of the kernel. The rest is written once, when the gateway starts, and the count goes on in
  it.
- **A policy always comes whole,** and never as a change of the last one. One that is in force
  already is not written again.
- **All the rules are read back** at the start and after each policy, as the lines that the same
  program writes. The gateway serves, and a policy is in force, once they are equal.
- **A stricter policy cuts the connections that it no longer allows,** since the refusals stand
  before what is open, in both ways.

## Consequences

- One limit holds for the whole life of a job, whatever number of policies it lives through.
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
