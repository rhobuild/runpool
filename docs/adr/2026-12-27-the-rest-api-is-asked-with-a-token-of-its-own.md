# The REST API of GitHub is asked with a token of its own

- Date: 2026-12-27

## Status

Accepted.

## Context

`github.com/actions/scaleset`, the client that the controller asks GitHub through, speaks to the
Actions service. That service knows an address and a runner group by their names, and says neither
whether a repository is public, nor which repositories a group is open to, nor whether a runner is
connected. GitHub's REST API says all of it.

The client makes a few calls to that API for itself. It exports neither the function that makes them
nor the token of a GitHub App that they carry. It does export what signs the request for such a
token.

## Decision

- **`internal/githubactions` asks the REST API itself,** for what the Actions service does not say. It
  asks by the same transport as the client, with the same limits of time, and its failures are the
  errors of that package.
- **A personal token goes with the call as it is.** For an App, the package asks GitHub for an
  installation token, keeps it in memory alone and leaves it a minute before its end. The calls that
  need one together ask for one.
- **The client goes on getting and renewing the token of its own calls.** Both are signed by one key,
  which is read once.
- **An installation token that GitHub refused is left,** since it has the permissions that the App had
  when it was given. The next call sees what somebody permitted meanwhile.

## Consequences

- An App asks for two installation tokens in an hour in place of one.
- Renewing a token is a concern of Runpool too, and no longer of the client alone. The rest of
  [A secret is in a file that its owner alone may open](2026-12-29-a-secret-is-in-a-file-that-its-owner-alone-may-open.md)
  stays as it is.
- When the client exports its token or these calls, ours leave.

## Alternatives considered

- **A client of the whole REST API,** such as `go-github` with a package that renews the tokens of an
  App. It brings hundreds of calls for the five that are needed, and a second transport to hold to the
  same limits.
- **A copy of the client with the function exported.** Each new version of the client would be joined
  to it by hand.
