# A target is at any host, and has one of three scopes

- Date: 2026-12-29

## Status

Accepted. In version 2 it takes the place of
[A target is any host the protocol serves, at any scope it defines](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-17-target-hosts-and-scopes.md).

## Context

The client of GitHub serves github.com, the hosts of ghe.com and any other one, which it takes for a GitHub
Enterprise Server. An Enterprise Server may have any name, so no rule on names tells one from a word that was typed
wrongly: only a call does.

GitHub registers the runners of an enterprise by another call than those of an organization or a repository. Its
address, `https://HOST/enterprises/NAME`, has the form of the address of a repository.

## Decision

- **No host is refused for its name.** An address begins with `https`, and has the host that was written.
  `doctor --config-only` warns of each host that GitHub does not run, and sends nothing to it.
- **An address names a repository, an organization or an enterprise.** `/enterprises/NAME` is always the third one,
  and never a repository of an owner called `enterprises`.
- **What an entry may say goes by the scope of its addresses.** An organization and an enterprise have a runner
  group, which has to be written, and a repository has none. One entry has not both kinds.
- **The secret of one file goes to one host alone.**
- **An address has one form, whatever it was written as,** and is held by it. The names keep their capitals, which
  tell no two of them apart.

## Consequences

- A host that was typed wrongly is known at the first call, which sends it the credential of the entry.
- Which hosts and which scopes somebody has seen working is another matter, and
  [the record on how a release is proved](2026-12-27-a-release-is-proved-on-the-machines-of-github.md) says it.

## Alternatives considered

| Form | Why not |
| --- | --- |
| github.com alone | Whoever has his code at ghe.com or on a server of his own could not use Runpool, and the client serves both |
| A field that says which hosts are Enterprise Servers | It would repeat what the address has, and whoever types one wrong types the other wrong too |
