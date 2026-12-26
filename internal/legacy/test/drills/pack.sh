#!/usr/bin/env bash
set -euo pipefail
# Put in a directory all that remote-harness.sh asks for: the helper that
# seeds the state, and an archive with the controller's Dockerfile, the
# program it copies and the database that the released schema wrote. The
# drills run where that directory is taken, which has no Go.
#
# Usage: internal/legacy/test/drills/pack.sh <dir>
if [ "$#" -ne 1 ]; then
  echo "usage: pack.sh <dir>" >&2
  exit 2
fi
dir=$(cd "$1" && pwd)
cd "$(dirname "$0")/../../../.."

GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o "$dir/drill-seed" ./internal/legacy/test/drills/seed
go run ./tools/build -platform linux/amd64
# macOS puts its own files in an archive unless it is told not to.
COPYFILE_DISABLE=1 tar --no-xattrs -czf "$dir/src.tgz" \
  .dockerignore build/controller dist/linux/amd64 internal/legacy/store/testdata/v1.0.0.db
