#!/usr/bin/env bash
set -euo pipefail
# Run the Docker client contract suite on the host under test.
#
# The suite runs on the host rather than inside a container because the
# contract under test is the daemon API itself, and the resource-envelope
# check reads cgroup v2 paths. The gate of a release and the SSH driver run
# this same file.
#
# RUNPOOL_CONTRACT_QUALIFY travels from the caller: in qualification mode
# the suite additionally requires the exact platform the reviewed lock
# names. No expected value travels with it — the suite embeds the
# reference and compares the host against it.
#
# Usage: internal/legacy/test/contract/docker/remote-harness.sh <dir with docker-contract.test>
if [ "$#" -ne 1 ]; then
  echo "usage: remote-harness.sh <dir with docker-contract.test>" >&2
  exit 2
fi
dir=${1:?usage: remote-harness.sh <dir with docker-contract.test>}

RUNPOOL_DOCKER_CONTRACT=1 "$dir/docker-contract.test" -test.v -test.count=1 -test.timeout=10m
