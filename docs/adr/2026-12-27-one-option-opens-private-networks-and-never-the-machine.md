# One option opens the private networks to jobs, and never the machine

- Date: 2026-12-27

## Status

Accepted. It takes the place of
[What the machine names is closed to jobs, and a default route is not](2026-12-27-what-the-machine-names-is-closed-to-jobs.md).

## Context

[The controller reads the networks of its machine](2026-12-26-the-controller-is-on-the-network-of-its-machine.md)
by itself, so that a gateway keeps a job out of them. The kernel does not say which of its ranges
are private. A company may use public addresses inside, and a VPN may lead to any range. The kernel
says something else: which ranges the machine treats in a way of their own.

An operator whose jobs work inside a company may want all of its networks open to them. The machine
that runs the jobs is another matter: who reaches it finds its services, its Docker networks and, in
a cloud, an address that gives the credentials of the machine to whoever asks.

## Decision

### What is closed

- **Every range that the machine names is closed to jobs,** public or private: in an address of an
  interface, in a route, a next hop or a rule of any table, whatever the kernel does with it.
- **A default route closes nothing,** also when it is written in pieces. Routes that lead on, and
  are equal in all but their range, are one way, and its widest ranges are a default route when they
  make more than three quarters of all addresses. What lies inside a piece and has a route of its
  own stays closed.
- **The private ranges are closed too,** `10.0.0.0/8`, `172.16.0.0/12` and `192.168.0.0/16`, and so
  is every range that is kept for a purpose and is not reached over the internet, whether the
  machine names it or not.

### What opens it

- **`allowPrivateCIDRs` opens a range that is closed,** also a public one, within the limits of every
  allowance.
- **`unsafePrivateNetworks` opens the private ranges and the networks that the machine names.**
- **Neither opens the machine unless it is named.** The addresses that the machine takes for itself,
  the networks of its container engine and the addresses by which clouds serve their machines stay
  closed under the option and under an allowance that is broader. An allowance opens of them what it
  names, but for the network by which the gateways lead out,
  [which nothing opens](2026-12-25-a-job-has-a-closed-network-and-a-gateway-that-routes.md).
- **The option opens none of the ranges that are kept for a purpose,** such as `100.64.0.0/10` and
  link-local, also where the machine has a network in one. Clouds serve their machines from both,
  and a route to what they serve reads as a network. Whoever has a network of his own there names it.
- **What `denyCIDRs` names stays closed** under both.

### What is not known

- **A list of the machine that cannot be whole gives no rules at all,** and never rules with less
  closed. With private networks open, nothing else would close what is missing in it.

## Consequences

- **A job that needs a service of its own machine** needs the address of it in `allowPrivateCIDRs`,
  also with `unsafePrivateNetworks`.
- **Under `unsafePrivateNetworks` a cloud that serves its machines from a private range,** such as a
  virtual router, is open to jobs, and the operator names it in `denyCIDRs`.
- **Where the container engine has a network on the office itself,** as a macvlan with a parent, that
  range is of the engine. The option opens none of it, and an allowance that names it does.
- **On a machine that sends all its traffic through a VPN, a job has the internet through it,** and
  none of the networks behind it that have a route of their own. One of public addresses that has
  none is open to every job.
- **A public server to which the machine has a route is closed,** such as a server of names that
  DHCP writes as a route. A job asks its names through its gateway, so it needs that server only when
  it speaks to it by its address.
- **A machine that holds the routes of the whole internet,** as one that speaks BGP, closes the
  internet to its jobs.
- **A network that only the router of the machine knows is not closed by what the machine names,**
  nor one behind IPsec that has policies and no route: the kernel tells those to `CAP_NET_ADMIN`
  alone.
- **The operator names in `denyCIDRs` each network of public addresses that is left open.**

## Alternatives considered

| Form | Why not |
| --- | --- |
| To close the private ranges alone | A network of public addresses behind the machine would be open to every job, and nothing would say so |
| To leave out only a default route of one piece | A VPN writes two halves, or all but the private ranges, so that they go before the route that is there. Each piece would be closed, and with them the internet |
| To open each public range that has a route | What a company reaches by a route of its own is most often its own. One line opens what was closed too much, and nothing shows what was opened too much |
| `unsafePrivateNetworks` opens the machine too | Who opens an office does not mean the machine that runs the jobs, and nothing would warn him. To open more in a later version breaks no file, and to close more does |
| `unsafePrivateNetworks` opens `100.64.0.0/10` too | It would serve who joins his machines by a VPN that numbers them there. It would also open each address of a cloud there that nobody listed, and one of them is enough to lose the credentials of the machine |
