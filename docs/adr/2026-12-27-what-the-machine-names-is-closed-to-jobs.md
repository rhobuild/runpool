# What the machine names is closed to jobs, and a default route is not

- Date: 2026-12-27

## Status

Superseded by
[One option opens the private networks to jobs, and never the machine](2026-12-27-one-option-opens-private-networks-and-never-the-machine.md).

## Context

[The controller reads the networks of its machine](2026-12-26-the-controller-is-on-the-network-of-its-machine.md)
by itself, so that a gateway keeps a job out of them. The kernel does not say which of its ranges
are private. A company may use public addresses inside, and a VPN may lead to any range. The kernel
says something else: which ranges the machine treats in a way of their own.

## Decision

- **Every range that the machine names is closed to jobs,** public or private: in an address of an
  interface, in a route, a next hop or a rule of any table, whatever the kernel does with it.
- **A default route closes nothing,** also when it is written in pieces. Routes that lead on, and
  are equal in all but their range, are one way, and its widest ranges are a default route when they
  make more than three quarters of all addresses. What lies inside a piece and has a route of its
  own stays closed.
- **`allowPrivateCIDRs` opens a range that is closed by this rule,** also a public one, within the
  limits of every allowance. An address of the machine itself or a network of its container engine
  stays closed under one that is broader.
- **`unsafePrivateNetworks` opens all that this rule closes.** What `denyCIDRs` names stays closed
  under both.

## Consequences

- **On a machine that sends all its traffic through a VPN, a job has the internet through it,** and
  none of the networks behind it that have a route of their own. One of public addresses that has
  none is open to every job.
- **A public server to which the machine has a route is closed,** such as a server of names that
  DHCP writes as a route. A job asks its names through its gateway, so it needs that server only when
  it speaks to it by its address.
- **A machine that holds the routes of the whole internet,** as one that speaks BGP, closes the
  internet to its jobs.
- **A network that only the router of the machine knows is not closed by this rule,** nor one behind
  IPsec that has policies and no route: the kernel tells those to `CAP_NET_ADMIN` alone.
- **The operator names in `denyCIDRs` each network of public addresses that this rule leaves open.**
  The private ranges are closed whether the machine names them or not.

## Alternatives considered

| Form | Why not |
| --- | --- |
| To close the private ranges alone | A network of public addresses behind the machine would be open to every job, and nothing would say so |
| To leave out only a default route of one piece | A VPN writes two halves, or all but the private ranges, so that they go before the route that is there. Each piece would be closed, and with them the internet |
| To open each public range that has a route | What a company reaches by a route of its own is most often its own. One line opens what was closed too much, and nothing shows what was opened too much |
