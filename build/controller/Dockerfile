# The controller image. `go run ./tools/build` compiles the program first, and
# this copies it, so the image holds the file that was compiled and no
# compiler.
#
# CGo is off because the SQLite driver is pure Go (see
# docs/adrs/2026-08-11-sqlite-driver.md), so the binary is static and
# the image is distroless: no shell, no package manager, nothing for a
# compromised process to reach for beyond the base image's CA
# certificates, timezone data and passwd.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
ARG TARGETARCH
COPY dist/linux/${TARGETARCH}/runpool /usr/local/bin/runpool

# The controller runs as root because the Docker socket's group is not
# portable across hosts, and the socket already confers host-root
# authority: dropping to a non-root uid would obscure that without
# reducing it. The root filesystem is read-only and capabilities are
# dropped in the deployment manifest, where those choices are visible to
# whoever deploys it.
#
# Numeric, because a name has to resolve against the image's passwd and
# uid 0 never does.
# hadolint ignore=DL3002
USER 0
ENTRYPOINT ["/usr/local/bin/runpool"]
CMD ["serve"]
