# The GitHub client is pinned to a commit

- Date: 2026-12-26

## Status

Accepted.

## Context

The controller asks GitHub through `github.com/actions/scaleset`. Over HTTP/2 a client sends all of
its calls by one connection, and such a connection may die with nobody told: a firewall forgets it,
or the network of the host changes. The newest release, v0.5.0, does not look for that, and the
system notices it only after minutes. Until then a call on that connection ends at its limit of time,
and the next one goes by the same connection and ends there too.

The commit `f7a32d45d7d7`, of 2026-12-16, is on `main` of the client, and no tag holds it. Its
connections send a ping after 30 seconds with nothing received, and close when no answer comes in 10
more.

## Decision

- **`go.mod` names that commit,** as `v0.5.1-0.20261216115055-f7a32d45d7d7`. `go.sum` holds its hash,
  as it does for a release.
- **The first release that holds the commit takes its place** and ends this exception. Every other
  direct dependency there is a release. Dependabot reads the version of a commit as older than the
  next release, and proposes that one in a pull request of its own.
- **The two times are the client's,** and the controller sets none.

## Consequences

- A connection that died is closed within 45 seconds, by `TestADeadConnectionIsAnErrorInTime`,
  and what is asked next goes by a new one. The poll of the service asks again by it, and shows no
  failure.
- That time is the connection's, and not each call's. A call lasts to its own limit when no new
  connection serves either, and one that waits for the token that another call is asking for lasts as
  long as that one.
- All of it holds over HTTP/2 alone, since HTTP/1.1 has no ping. Behind a proxy that opens TLS, or
  with a GitHub Enterprise Server that speaks HTTP/1.1, a call on a dead connection ends at its
  limit.

## Alternatives considered

- **To set both times on the connection that the controller makes,** with v0.5.0. The controller
  would then keep a copy of what the client decides.
