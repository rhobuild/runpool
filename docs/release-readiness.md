# Release readiness

A version is **release-qualified** only when every gate of its own release has
passed for its exact commit and image digests. This document contains the
objective publication gates of the releases of this tree, and at the tag of a
published version those of that one; it is not a development log.

## Where a release is proved

Every gate runs on machines that GitHub hosts, and none waits for another one.
Six of them have a Docker Engine that the repository chooses, by its exact
version, its image store, its system and its architecture.
[The support matrix](reference/support-matrix.md#where-a-release-is-proved) names
them, and says what no machine of a release proves.

Those engines are where the evidence comes from, not an operator-side version pin.
Runtime admission requires Docker Engine 28.0 or newer and the capabilities it
uses. A newer daemon is not rejected for being newer, but it does not become a
tested or supported platform until it passes the relevant live matrix.

## Required gates

Whether a given version cleared them is not recorded here. The release workflow
publishes only when each gate that it runs has passed, and the `release.json` that
ships with a release names the commit, the image digests, the engine of each proof
and the checksum of each standalone artifact.

| Gate | Completion evidence |
| --- | --- |
| Hermetic CI | `ci.yml` passes the rules of the Go code, race, sqlc parity, builds, vulnerability scan, and image build; `ci-gate` reads the result of each of its jobs |
| Candidates on each engine | Each of [the six machines](reference/support-matrix.md#where-a-release-is-proved) pulls both candidates by digest with no login, finds that they are of this commit and this version, and passes every Docker suite with that capsule, as [the page of the checks](maintainers/ci.md#the-images-of-a-release) tells; `release.json` names the engines, and the release has it |
| Durability and lifecycle | The durability suite and the lifecycle drills of that commit pass without skips, on a named volume of a real daemon |
| Controller end-to-end workload | The exact controller runs in `shared-daemon`, receives real fixture assignments, launches the exact capsule candidate under restricted egress, completes checkout, dependency download, Docker build and registry push, proves cache reuse and generation isolation, survives `SIGKILL` through successor adoption, removes owned resources, and preserves unrelated container and network sentinels by exact id and the volume sentinel by name; `release.json` names the engine of that machine |
| Host topology contracts | Shared mode enforces positive reserves, restricted egress, organization runner-group isolation, ownership-verified cleanup and idle-uplink recovery. The hermetic suite holds that the reserves are positive and that an organization on a shared daemon names a runner group; the controller end-to-end workload runs in that mode, for a repository and under restricted egress; the Docker suites hold the cleanup and the recovery |
| Scheduling and swap envelope | Global and tier parallelism constrain provider announcements and local admission through restart and quarantine; preflight proves the worst admitted CPU, memory, and swap set plus host reserve fits; a real capsule drives pages beyond `memory.max`, observes non-zero `memory.swap.current`, and attributes an inner workload's OOM through the aggregate cgroup |
| Immutable release candidates | Controller and capsule images are built once, before the gates that judge them, and identified by digest; the standalone binary and completions are retained by checksum; publication promotes or downloads those exact bytes without rebuilding, once a program has compared both digests and each file with `release.json` |
| Exact engine | Each machine asks its engine what it is, and fails when a word of its name is not true |
| Statement of the proof | `release.json` is written only when each machine and the end-to-end workload left a proof of this version, this commit and both digests, when each standalone binary is the program that the machines found in the controller image, and when no image and no binary is for an architecture that no machine has |
| External security review | Findings affecting the release boundary are [resolved or explicitly accepted](security/review-findings.md) before release approval |
| Release authorization | The protected `release` environment approves publication only after all prior gates pass |

The controller end-to-end workload also needs access to its protected fixture.
That is an infrastructure prerequisite, not a substitute for a passing gate.

The upstream provider contracts are no gate of a release. They run each week
against the real GitHub, with short-lived GitHub App installation tokens and
without skips, and `release.json` says how the last run on `main` ended.

## Release mechanics

A protected SemVer tag starts the release workflow. The workflow:

1. compiles the programs of that commit once for each platform, and pushes
   immutable controller and capsule candidates that hold them; the standalone
   binary is the controller image's own file;
2. runs the gate of every change, whose Docker suites judge those two images on
   each of the six machines;
3. drives that controller and that capsule with real jobs of GitHub, once a
   reviewer lets it use the fixture;
4. states in `release.json` what proved them, and ends when a proof is missing;
5. waits for the approval of the protected `release` environment;
6. compares the statement with the tag, the commit, both digests and the
   standalone artifacts, and ends when one is not what was proved;
7. promotes those image digests, without rebuilding anything;
8. creates provenance and SBOM attestations; and
9. creates a draft GitHub release, with those artifacts and `release.json`.

The workflow cannot publish from a branch, a different commit, a different image,
a different binary or a later rebuild, or without the proof of each engine and of the
end-to-end workload.

## Release decision

Do not publish while any required gate above is outstanding. Green hermetic CI
is necessary but does not substitute for the controller end-to-end evidence,
the external security review, or the suites on each engine.
