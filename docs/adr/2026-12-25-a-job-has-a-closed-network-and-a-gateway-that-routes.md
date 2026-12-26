# A job has a closed network of its own, and a gateway that routes

- Date: 2026-12-25

## Status

Accepted. This is the network of version 2.

## Context

A job may give itself any address, route or interface in its container, so what it reaches is
decided outside of it. It may reach neither its machine nor the networks around it unless its
profile says so, and never another job.

Its steps also need more than HTTP: git over ssh, UDP, `ping`, and tools that do not read
`HTTP_PROXY`.

## Decision

### The closed network

- **Each job has a Docker network of its own,** of the driver `macvlan`, `internal`, with no
  `parent` and no IPv6. The job and its gateway are the only containers on it.
- **It closes by its form.** With no parent, Docker hangs it from a link of the kind `dummy` that it
  makes for that network
  ([`macvlan_network.go`](https://github.com/moby/moby/blob/docker-v29.10.2/daemon/libnetwork/drivers/macvlan/macvlan_network.go)).
  The kernel gives a frame for another container of the network to that container, and every other
  frame to the link
  ([`macvlan.c`](https://github.com/torvalds/linux/blob/v7.0/drivers/net/macvlan.c)), which throws
  away all that it is given
  ([`dummy.c`](https://github.com/torvalds/linux/blob/v7.0/drivers/net/dummy.c)). So the only
  neighbour of a job is its gateway, whatever address, route or interface it makes for itself.
- **Runpool reads the network back before a container is on it,** and refuses one that hangs from a
  named interface: the settings of a Docker daemon reach each network that says none.

### The gateway

- **It routes.** It is a container on that network and on the uplink, the network that leads out. It
  forwards the packets of the job under its own address, and has one capability, `NET_ADMIN`.
- **It serves nothing itself but DNS,** and passes each question whole to Docker's resolver. The
  only connections of its own are to the servers that this resolver asks from inside the container,
  a private one of the operator among them.
- **The job has it as its default route and its only resolver.** Runpool sets no proxy variable.
- **A job starts after the gateway says that it is ready,** once its rules were read back from the
  kernel. Until then the kernel of the gateway forwards what comes.

### What the gateway lets through

A packet that the gateway is asked to forward meets these in order:

1. From the uplink, the answer that a packet of an open connection was too long for the way:
   forwarded, whoever says it.
2. The range of the uplink, where the machine and the gateways of other jobs are: refused.
3. A range that the operator denies: refused.
4. An address that the job's profile allows: it goes on to 6.
5. Any other range that is closed to jobs: refused. Which ranges those are is not part of this
   record.
6. A new connection over the limit of the job, 1,024: refused. The number is a constant of the code
   and not of this record.
7. A packet of an open connection, or a new connection from the job to the uplink: forwarded.
   Everything else is dropped.

- **Step 1 is there because a machine speaks from a closed address.** One whose way out takes
  shorter packets than its networks says so from its own. A sender that does not hear it sends the
  same packet again until it gives up.
- **The refusals stand before what is open, and go both ways.** What the job sends to a closed range
  is refused, and what comes from one by the uplink is dropped. So a policy that
  [is renewed](2026-12-26-the-gateway-keeps-its-count-through-each-policy.md) also rules the
  connections that are open.
- **A refusal is an answer,** of the type `icmp-admin-prohibited`, so a client that connects fails
  at once with "no route to host". The kernel limits such answers to a few for each address, so the
  gateway has `net.ipv4.icmp_ratemask` at 6160: the default, 6168, without that kind.
- **The limit keeps one job from filling the machine's table of connections.** It is asked of new
  ones alone: asked of every packet, it would also cut those that the job already has.
- **The policy is asked of the address of each packet,** and never of a name. A name that changes
  its address opens nothing.
- **No IPv6 passes.** The gateway has it off, and its rules for it drop everything.

## Consequences

- A job reaches every port of the public internet, by TCP, UDP and ICMP. What the operator denies is
  closed to every job, whatever a profile allows.
- A job whose gateway has ended reaches nothing outside its own container.
- A refusal has no words: the reason is in the policy, and the client does not hear it.
- A service that has IPv6 alone is not reached. IPv6 enters with a policy for that family, and with
  every property of this record shown for both.
- The way through the gateway costs a job some speed.
- The kernel of the machine needs `macvlan`, `dummy` and the modules of the gateway's rules, and
  keeps them loaded. With `nftables` as its firewall, Docker
  [leaves forwarding to the operator](https://docs.docker.com/engine/network/firewall-nftables/).
- The form rests on Docker's source, since its pages do not say what a network with no parent hangs
  from. Another engine could take the same request and hang it from a real interface. So each
  version of an engine has to show, on the machine, that the parent is a `dummy`.
- A machine whose own firewall drops everything hears no job, and that proves nothing. The workflow
  `skeleton` judges its line `controller-is-witness` only where an open container was heard.
- The wall between a job and its machine is another decision. One behind which this network does not
  work opens this record again.

## Alternatives considered

| Form | Why not |
| --- | --- |
| A proxy in the gateway | It carries HTTP and what a client tunnels by `CONNECT`, and not git over ssh, UDP or `ping` |
| A gateway that routes, on an internal bridge | In a trial on Engine 28.5 the host dropped the packets before the gateway saw them. The way around it is a rule of Runpool in the firewall of the host |
| `ipvlan` with no parent | By its source, the kernel can hand what is for no container of the network to the host's own stack ([`ipvlan_core.c`](https://github.com/torvalds/linux/blob/v7.0/drivers/net/ipvlan/ipvlan_core.c), `ipvlan_xmit_mode_l2`) |
| A tunnel to the gateway over a bridge, by vxlan, ipip or gre | DNS and UDP crossed it, and no TCP connection did |
| A tunnel by a socket on a shared volume | It serves a network that closes and does not route, and this one routes |
| An interface that Runpool moves into the job from the host | It needs a program of Runpool as root in the network of the host, for what Docker does by itself |
| Step 1 for the address of the machine alone | A router on the way says it too, from an address of its own that may be closed |
