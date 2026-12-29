# Runpool documentation

Documentation is organized by the question it answers.

## Understand the system

- [Product contract](product-contract.md): guarantees, exclusions, and
  compatibility surfaces.
- [Architecture](architecture.md): component boundaries, durable identity,
  recovery, capacity, and storage.
- [Threat model](security/threat-model.md): trust boundary, defences, one
  known weakness, and accepted exposure.
- [Architecture decision records](adr/README.md): decisions that constrain
  implementation and operations.

## Operate Runpool

- [Deployment](deployment.md): the Compose contract, what a platform has to
  provide, credentials, upgrades, and removal.
- [Compose configuration example](https://github.com/rhobuild/runpool/blob/v1.3.0/deploy/compose/config.example.yaml):
  multi-target file-mode deployment without embedded credentials.
- [Runbook](runbook.md): startup, pressure response, backup, restore, upgrade,
  rollback, cleanup, and uninstall.
- [Configuration reference](reference/configuration.md): settings, defaults,
  and validation.
- [CLI reference](reference/cli.md): generated command and flag reference.
- [Command reference of version 2](cli.md): each command with its exit codes
  and its options, as its help says them.
- [Status API](reference/status-api.md): structured status contract.
- [Support matrix](reference/support-matrix.md): runtime compatibility, the
  machines that prove a release, and provider scope.

## Maintain Runpool

- [Continuous integration](maintainers/ci.md): what each gate proves, where it
  runs, and the names the workflows use.
- [Repository settings](maintainers/repository-settings.md): GitHub rulesets,
  environments, Actions permissions, and security features required before
  public launch.
- [Security review scope](security/review-scope.md): where the release boundary
  runs, the evidence that already exists, and what a review must answer.
- [Security review findings](security/review-findings.md): the register that
  keeps the release authorization gate closed until findings are closed.

The [security policy](../SECURITY.md), [support policy](../SUPPORT.md), and
[contribution guide](../CONTRIBUTING.md) live at the repository root so GitHub
can surface them automatically.
