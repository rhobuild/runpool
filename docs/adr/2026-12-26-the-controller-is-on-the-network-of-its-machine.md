# The controller is on the network of its machine, and Docker always starts it

- Date: 2026-12-26

## Status

Accepted.

## Context

[A job has a closed network](2026-12-25-a-job-has-a-closed-network-and-a-gateway-that-routes.md),
whose gateway keeps a job from its machine and from the networks around it, unless its profile says
so. So the controller has to know the addresses of both, and to hear when one comes or goes. It also
has to prove, before it takes a job, that nothing of a job reaches the machine. A container on a
network of its own sees none of that.

Docker can end and start again under a controller that has jobs. What becomes of both depends on two
settings: the restart policy of the controller's container, and `live-restore` of Docker, which is
off unless an operator turns it on.

## Decision

- **The controller runs on the network of its machine,** `network_mode: host`, as root with no
  capability at all.
- **It reads the networks of the machine by itself,** and listens to the news of the kernel. It is
  also the witness of the proof: what a job must not reach is a port that the controller opens.
- **Its container has `restart: always`.**
- **Runpool works with `live-restore` off and on,** and never changes that setting. The guide for
  operators recommends it and says what each value does to a job.

## Consequences

Four machines of GitHub gave the same answers, with Docker Engine 29.10.2 on Ubuntu 24.04 and 26.04,
amd64 and arm64
([run 51992217519](https://github.com/rhobuild/runpool/actions/runs/51992217519)):

| Docker | `live-restore` | The job | The controller |
| --- | --- | --- | --- |
| Restarted or killed | On | Lives to its end | Runs on, and reaches Docker again by the same socket |
| Restarted | Off | Ends with 143 | Started by Docker |
| Killed | Off | Ends with 143, once Docker is back | Started by Docker. With `unless-stopped` it was still down after a minute |

- In each case the controller told how the job ended, and left nothing of it.
- **A controller that was stopped by hand starts again with Docker.** `docker compose down` removes
  its container, and so puts it out for good.
- **A port that the controller opens is a port of the machine,** and no `ports:` of a Compose file
  limits it. So each one that stays open is opened on an address that is chosen for it. The port of
  the witness is on every address of the machine, since the proof asks about each. It answers
  nothing, and closes with the proof.
- **A platform has to leave the network of the service as the file says.** By its source,
  Coolify 4.7.13 adds none of its networks to a service that has `network_mode`. Dokploy 0.32.0 adds
  its own to a service that is given a domain, whatever its `network_mode`, and Docker Compose
  refuses a service that has both. So there the controller is given no domain and no network.
  A Swarm stack does not take `network_mode`.
- **A Docker with `userns-remap`** does not take a container on the network of its machine
  ([Docker's page](https://docs.docker.com/engine/security/userns-remap/#user-namespace-known-limitations))
  unless the container is left out of the remapping, with `userns_mode: host`. No run has tried it.

## Alternatives considered

| Form | Why not |
| --- | --- |
| A second container on the network of the machine, which reads for the controller | One more thing that can stop. An answer that is cut between the two would open a job to a network that nobody named |
| Docker's own list of networks alone | It lacks what Docker did not make: the addresses of the machine, a VPN, the bridges of another program |
| `CAP_NET_ADMIN` for the controller | Reading the networks and hearing their changes asks for no capability |
| `restart: unless-stopped` | After a kill with `live-restore` off, Docker ends the containers that it finds alive and takes them for stopped by a person, so no job is taken until somebody starts the controller |
| To demand `live-restore` | It is a setting of the whole machine, which other services share |
