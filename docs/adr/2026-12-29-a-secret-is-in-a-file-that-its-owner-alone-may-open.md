# A secret is in a file that its owner alone may open

- Date: 2026-12-29

## Status

Accepted. In version 2 it takes the place of
[A deployment authenticates as a GitHub App, not only as a person](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-17-github-app-credentials.md)
and of
[Credential file readability is deployment policy](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-09-01-credential-file-readability-is-deployment-policy.md).

## Context

A token of GitHub is of one person: it has his permissions, and ends when he leaves or on its date. A GitHub App
is of the organization, and is installed where it is needed. GitHub opens the runners of an enterprise to a token
alone.

The secret of either one is worth what Runpool may do at GitHub. Whoever deploys does not always choose the mode
of the file that has it: a platform may make it, and make it again, with a mode of its own.

## Decision

- **A credential for GitHub is a token or an App,** and each one is a form of its own in the file:
  `githubTokenFile`, or `githubApp` with its client ID, the number of its installation and `privateKeyFile`.
- **The configuration names the file of a secret, and never has the secret.** None comes from a variable of the
  environment either, which whoever may ask Docker about the container reads.
- **A file whose mode gives anything to its group or to others is refused,** and the error has the commands that
  correct it. On a system whose modes do not say who may read a file, each one is.
- **`unsafeFilePermissions: true` accepts the file of that credential whatever its mode and its owner are.** It is a
  yes or a no, is of one credential, and gives a warning also while the mode is a good one.
- **What is no matter of the mode holds with it too:** the secret is in a regular file of at most 1 MiB, and is read
  by the descriptor whose mode was judged.

## Consequences

- An organization runs Runpool on a credential that no person takes with him.
- The key of an App does not end by itself, so one that leaks has to be taken out at GitHub.
- With `unsafeFilePermissions` other accounts of the machine may read the secret, and may change it. Whoever writes
  it accepts both.

## Alternatives considered

| Form | Why not |
| --- | --- |
| A word for each degree: the group may read, all may read, any mode | Whoever accepts one accepts that somebody else has the secret, and three words for it are three things to choose from |
| To accept a wider file and say so in the log | Whoever reads the configuration would still believe that it is refused |
| To correct the mode | The file is of whoever deploys, and may be on a disk that takes no change |
