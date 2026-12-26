# The gateway keeps the count of a job through each policy

**Status:** accepted
**Date:** 2026-12-26

Amends [A job has a closed network of its own, and a gateway that routes](2026-12-25-a-job-has-a-closed-network-and-a-gateway-that-routes.md)
in *What the gateway does*, which is whole here, and in what it says of the limit under a new
policy. The network, and what the trial measured, stand.

## Context

The kernel keeps the number of open connections in the rule that asks for it
([`xt_connlimit.c`](https://github.com/torvalds/linux/blob/v7.0/net/netfilter/xt_connlimit.c)).
A table that is replaced whole begins it at none, so each policy would give a job the limit again.

A machine whose way out takes shorter packets than its networks says so from its own address, which
is closed to a job. A sender that does not hear it sends the same packet again until it gives up.

## Decision

A packet that the gateway is asked to forward meets these in order:

1. From the uplink, the answer that a packet of an open connection was too long for the way:
   forwarded, whoever says it.
2. The range of the uplink, where the machine and the gateways of other jobs are: refused.
3. A range that the operator denies: refused.
4. An address that the job's profile allows: it goes on to 6.
5. Any other range that is closed to jobs: refused.
6. A new connection over the limit of the job, 1,024: refused. The number is a constant of the code
   and not of this record.
7. A packet of an open connection, or a new connection from the job to the uplink: forwarded.
   Everything else is dropped.

- **Steps 3 to 5 are one chain, and a policy replaces that chain alone,** in one step of the kernel.
  The rest is written once, when the gateway starts, and the count goes on in step 6.
- **All the rules are read back** at the start and after each policy, as the lines that the same
  program writes. The gateway serves, and a policy is in force, once they are equal.
- **A job starts after the gateway says that it is ready.** Until then the kernel of the gateway
  forwards what comes.
- **The refusals stand before what is open, and go both ways,** so a stricter policy also cuts the
  connections that it no longer allows. What the job sends is refused with an answer,
  `icmp-admin-prohibited`, and what comes from the uplink is dropped.
- The kernel limits such answers to a few for each address, so the gateway has
  `net.ipv4.icmp_ratemask` at 6160: the default, 6168, without that kind.
- **The limit is asked of new connections alone.** Asked of every packet, it would also cut the
  connections that a job already has.
- **The policy is asked of the address of each packet,** and never of a name.
- **No IPv6 passes.** The gateway has it off, and its rules for it drop everything.

## Consequences

- An address that a stricter policy closes can still say that a packet was too long, while the
  kernel remembers the connection. What the job sends there is refused.
- That the count goes on was read, in what the kernel builds anew for a change of rules
  ([`nf_tables_api.c`](https://github.com/torvalds/linux/blob/v7.0/net/netfilter/nf_tables_api.c),
  `nf_tables_commit`), and not run. It holds with the `nf_tables` form of `iptables`, which the
  image has: the older form replaces the whole table for any change.

## Alternatives considered

| Form | Why not |
| --- | --- |
| The whole table for each policy | The count begins at none |
| Step 1 for the address of the machine alone | A router on the way says it too, from an address of its own that may be closed |
