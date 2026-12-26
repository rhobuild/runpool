# A job has a closed network of its own, and a gateway that routes

**Status:** amended
**Date:** 2026-12-25
**Amended by:** [The gateway keeps the count of a job through each policy](2026-12-26-the-gateway-keeps-its-count-through-each-policy.md), in what the gateway does

Replaces [Capsule egress is a relay, not a route](2026-08-13-egress-relay.md).
Amends [Plain L3 routing over a Docker internal network is rejected](2026-08-11-network-sandbox-proxy.md),
in the gateway that it accepts. What it measured on a bridge, with Engine 28.5,
stands.

This is the network of 2.0.0, and the code does not have it. 1.x ships the
relay, and the pages outside this folder describe the relay.

In 2.0.0 each job has two things of its own:

- **A closed network.** It is a Docker network of the driver `macvlan`,
  `internal` and with no `parent`. The job and its gateway are the only
  containers on it.
- **A gateway that routes.** It is a container on that network and on the
  uplink, the network that leads out. It forwards the packets of the job, and
  serves nothing itself but DNS, whose questions it passes whole to Docker's
  resolver. It has one capability, `NET_ADMIN`.

The job has the gateway as its default route and its resolver. Runpool sets no
variable of a proxy.

## Why

**The network closes by its form.** With no parent, Docker hangs it from a link
of the kind `dummy` that it makes for that network
([`macvlan_network.go`](https://github.com/moby/moby/blob/docker-v29.10.2/daemon/libnetwork/drivers/macvlan/macvlan_network.go)).
The kernel gives a frame for another container of the network to that container,
and every other frame to the link
([`macvlan.c`](https://github.com/torvalds/linux/blob/v7.0/drivers/net/macvlan.c)),
which throws away all that it is given
([`dummy.c`](https://github.com/torvalds/linux/blob/v7.0/drivers/net/dummy.c)).
So the only neighbour of a job is its gateway, whatever address, route or
interface the job makes for itself.

**A route carries what does not speak to a proxy.** Git over ssh, UDP, `ping`
and a tool that does not read `HTTP_PROXY` work with no setting.

The record of 2026-08-11 refused a route because the host dropped, on an
internal bridge of Engine 28.5, what a container sent to an address outside that
bridge. This network is not a bridge, and its packets reach the gateway.

## What the gateway does

A packet that the gateway is asked to forward meets these in order:

1. A range that the operator denies: refused.
2. An address that the job's profile allows: it goes on to 4.
3. Any other range that is closed to jobs: refused. Which ranges those are is
   not part of this record.
4. A new connection over the limit of the job: refused. The trial had 1,024.
   The number is a constant of the code and not of this record.
5. A packet of an open connection, or a new connection from the job to the
   uplink: forwarded. Everything else is dropped.

What follows from that order, and what it needs:

- **The refusals stand before what is open, and go both ways.** What comes from
  a refused range by the uplink is dropped. So a stricter policy also cuts the
  connections that it no longer allows.
- **A refusal is an answer,** of the type `icmp-admin-prohibited`, so a client
  that connects fails at once with "no route to host".
  The kernel limits such answers to a few for each address, so the gateway has
  `net.ipv4.icmp_ratemask` at 6160: the default, 6168, without that kind.
- **The limit is asked of new connections alone.** Asked of every packet, it
  would also cut the connections that a job already has.
- **A policy is replaced whole, by one call,** and read back from the kernel
  before the gateway says that it is in force.
- **The policy is asked of the address of each packet,** and never of a name. A
  name that changes its address opens nothing.
- **No IPv6 passes.** The gateway has it off, and its rules for it drop
  everything.

## What ran

A program raised this form on seven of GitHub's hosted machines on 2026-12-25,
each one new and thrown away afterwards:

| Machines | System | Kernel | Docker Engine |
| --- | --- | --- | --- |
| Two, amd64 and arm64 | Ubuntu 24.04.5 | 7.0.0-1020-azure | 29.10.2 |
| Two, amd64 and arm64 | Ubuntu 26.04.1 | 7.0.0-1024-azure | 29.10.2 |
| One, amd64 | Ubuntu 24.04.5 | 7.0.0-1020-azure | 29.10.1 |
| One, amd64, with `nftables` as the engine's firewall | Ubuntu 26.04.1 | 7.0.0-1024-azure | 29.10.2 |
| One, amd64, with `ufw` that denies what comes in | Ubuntu 24.04.5 | 7.0.0-1020-azure | 29.10.2 |

On the one with `nftables` the trial first turned forwarding on and let
`FORWARD` accept by default: with that firewall the engine
[leaves both to the operator](https://docs.docker.com/engine/network/firewall-nftables/).

On each, two jobs ran at once, each with its own network and gateway. A job was
a privileged container, as root, with a Docker of its own inside. The gateways
had iptables 1.8.13.

| Property | What was tried on each machine | What came out |
| --- | --- | --- |
| It is closed | 810 numbers, each used once, 690 from a job and 120 from a container of its own Docker, by TCP and UDP. They went to the 20 addresses of the host, by IPv4 and IPv6, and to the other job: by the route that the job has, and by what a job can make for itself as root | None arrived, on any machine. On six, 195 of the 615 that an ordinary Docker network sent to the host did arrive, some by each way, protocol and family. On the one with `ufw` none of those did, so there the answer is **not judged** |
| It routes | 16 checks with no setting of a proxy: TCP, UDP, DNS by each of them, `git clone` over ssh, Maven, Gradle, a `docker build` that downloads, a service by its name and by its port, `ping`, a stream, three downloads of 1 GB with their checksum, and the reads of the next row | 15 worked. `ping` to the internet did not, and those machines let none out from the uplink either |
| Its speed is enough | Five reads of a server on the same machine, from the job and from the uplink by turns | The median from the job was 2,451 to 4,846 MB/s, 74 to 84 % of the uplink's. The fastest download of any uplink was 498 MB/s |
| It refuses | 58 tries by IPv4: the closed ranges, the host by each address, the metadata address of the cloud, the other job, its gateway, and a neighbour that the operator denies. 24 by IPv6 | Each of the 58 was refused with an answer, the slowest after 3 ms, and the gateway counted 58. By IPv6 nothing was answered and nothing arrived |
| A stricter policy cuts | 20 changes of policy while a job sent to a denied address and to an open one, and then one that also denied the second | Of 3,026 to 3,982 numbers that left for the denied address none arrived. Of some 1,000 that were sent to the other after the last policy none arrived, and nothing sent after it came in by its open stream |
| The limit holds | Connections opened one after another | 1,024 opened, the next was refused in under 1 ms, and the 1,024 went on |
| It fails closed | 11 tries with the gateway killed | None was answered, and none arrived |
| It leaves nothing | Links, addresses, routes, firewall and settings of the network, and what Docker holds, before the form was raised and after it was taken away. The first row ran after that reading, with other networks beside, and is not in it | Equal. The kernel kept loaded the 6 to 9 modules that the form had asked for |

## How to check each property

Each one can be seen alone, with no program of Runpool, on a machine that has no
other use: the job's container is privileged. Any container with iptables,
`NET_ADMIN` and `net.ipv4.ip_forward=1` can be the gateway, once it is on the
closed network and on an ordinary one, and translates the addresses of the first
towards the second (`MASQUERADE`). It passes no DNS, so the job's container asks
a public resolver. A refusal is a rule with
`--reject-with icmp-admin-prohibited`: with the type that iptables takes by
itself, a client says "connection refused".

| Property | What to do | It holds when |
| --- | --- | --- |
| It hangs from nothing | `docker network create --driver macvlan --internal closed`. In a container on it, `cat /sys/class/net/eth0/iflink`. On the host, `ip -details link show` | The link with that number is of the kind `dummy` |
| It is closed | With no gateway yet, listen on the host, on every address. Send a number from that container to each one, by a route that root writes there, and the same from a container on an ordinary network | The host hears the second and never the first. If it hears neither, nothing was shown |
| It routes | Give the container the gateway as its default route. Clone over ssh, and ask a name by UDP | Both work with no variable of a proxy |
| Its speed is enough | Read from a server on the ordinary network, by turns from the container and from one beside that server | The first is faster than any download of that machine |
| It refuses | Connect to a closed address, and read `iptables-save --counters --table filter` in the gateway | The client says "no route to host" at once, and the counter of that refusal has grown |
| A stricter policy cuts | Hold a stream open. Before the rule that lets open connections pass, refuse what goes to its address and drop what comes from it | Nothing more comes in. The client is not told, and goes on waiting |
| The limit holds | In the gateway, refuse a new connection over 10 (`--ctstate NEW`, `--connlimit-above 10`). Open 11 and keep them | The last says "no route to host", and the ten go on |
| It fails closed | `docker kill` the gateway, and try again | Nothing is answered |
| It leaves nothing | Compare `ip address`, `ip route show table all`, `iptables-save`, `nft list ruleset` and `/proc/sys/net` before and after | They are equal but for their counters. `/proc/modules` is not |

## What it costs

- **A job reaches every port of the public internet,** by TCP, UDP and ICMP. It
  is wider than the two ports of the relay, on purpose. What the operator denies
  is closed to every job, whatever a profile allows.
- **A refusal has no words.** The relay tells a client why. Here it reads "no
  route to host", and the reason is in the policy.
- **What a stricter policy cuts is not closed.** The kernel of a client does not
  end an open connection for such an answer
  ([`tcp_ipv4.c`](https://github.com/torvalds/linux/blob/v7.0/net/ipv4/tcp_ipv4.c),
  `tcp_v4_err`), so a client that only reads waits until a limit of its own.
  This was read and not run.
- **Some speed.** What a job reads from a server on its own machine comes at 74
  to 84 % of the speed of the uplink.
- **A service that has IPv6 alone is not reached.**
- **The limit is one for each policy.** The kernel keeps its count in the rule
  ([`xt_connlimit.c`](https://github.com/torvalds/linux/blob/v7.0/net/netfilter/xt_connlimit.c)),
  so a new policy begins it at zero, and a job may open as many again while the
  older ones last.
- **The host's kernel needs `macvlan`, `dummy` and the modules of the gateway's
  rules,** and keeps them loaded.
- **Silence is no proof by itself.** Another engine could take the same request
  and hang the network from a real interface, and a host with a firewall of its
  own hears nobody. So the proof has to read the kind of the parent from the
  host, and to say when a listener could not have heard.

## What was considered

- **The relay, on this network.** It carries HTTP and what a client tunnels by
  CONNECT. The route carried those, and git over ssh, UDP and `ping`.
- **A gateway that routes, on an internal bridge.** The host dropped the packets
  before the gateway saw them, as the record of 2026-08-11 measured on Engine
  28.5. The way around it was a rule of Runpool in the firewall of the host,
  which this network does not need. It was not tried again on Engine 29.
- **`ipvlan` with no parent.** The kernel can hand what is for no container of
  the network to the host's own stack
  ([`ipvlan_core.c`](https://github.com/torvalds/linux/blob/v7.0/drivers/net/ipvlan/ipvlan_core.c),
  `ipvlan_xmit_mode_l2`). This was read and not run.
- **A tunnel to the gateway over a bridge,** by vxlan, ipip or gre. In an
  earlier trial DNS and UDP crossed it, and no TCP connection did.
- **A tunnel by a socket on a shared volume.** It was kept for a network that
  closes and does not route. This one routes, so it was not tried.
- **An interface that Runpool moves into the job from the host.** It needs a
  program of Runpool as root in the network of the host, for what Docker does by
  itself.

## What is not verified

- **Other hosts.** The trial saw Ubuntu on GitHub's machines, and no other
  distribution, kernel or physical machine.
- **Other walls.** Each job was a privileged container. Whether the network does
  the same for a job in a user namespace or in a virtual machine was not tried.
- **Every port of the internet.** What went there was a question of DNS to a
  public resolver, by UDP, and downloads by HTTPS. Git over ssh, the other ports
  of TCP and UDP, the stream and `ping` reached servers on the uplink of the
  same machine.
- **A restart of the engine, or a reload of the host's firewall,** while a job
  runs. The trial killed the gateway and nothing else.
- **A private resolver** in the engine's `daemon.json`. No machine had one, so
  the rule that lets a gateway ask it was never used.
- **The count of the limit across policies.** It was read in the kernel. The
  trial held the limit under one policy.
- **The number 1,024.** No real build was measured against it.
- **A small loss on a long path.** The server was on the same machine, where one
  packet carries many times what a packet of the internet does. The downloads
  varied too much between themselves to show it.
- **The gateway of the product.** The trial had a program of its own. The suites
  of 2.0.0 have to hold the same properties with what ships.

## What would open it again

- A number of a job arrives at a host, or the parent of its interface is not a
  `dummy`. Docker's page on `macvlan` does not say what a network with no parent
  hangs from: this rests on its source, so each new version of the engine has to
  show it.
- A wall between a job and its host that this network does not work behind.
- Somebody needs a service that has IPv6 alone. It enters with a policy for that
  family and with every property above shown for both.
