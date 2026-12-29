# What a job runs in, with the iptables of Ubuntu's own package put away: at /ubuntu,
# and by its name nowhere, so that the Docker inside has only the one that it is given.
# Its version is the one that Ubuntu gives today. busybox needs no library, so a file
# of it alone is an image for the Docker inside, which can ask no registry.
FROM ghcr.io/actions/actions-runner:2.339.1@sha256:c42d2486c3e48af611257202bf1616cceaa916d5b56d5a1c84a5a138d206e84f AS github

# What a job needs to build for the other architecture: the emulators, and a base.
FROM docker.io/tonistiigi/binfmt:qemu-v10.2.3@sha256:400a4873b838d1b89194d982c45e5fb3cda4593fbfd7e08a02e76b03b21166f0 AS emulators
# hadolint ignore=DL3029
FROM --platform=linux/amd64 docker.io/library/busybox:1.38.0@sha256:850f8d5ddea5167d5818f023fbbf809d9dcffc9d3c844e597e26b27b401ab7d5 AS amd64
# hadolint ignore=DL3029
FROM --platform=linux/arm64 docker.io/library/busybox:1.38.0@sha256:850f8d5ddea5167d5818f023fbbf809d9dcffc9d3c844e597e26b27b401ab7d5 AS arm64

FROM github
USER 0
RUN --mount=from=emulators,target=/of/emulators --mount=from=amd64,target=/of/amd64 --mount=from=arm64,target=/of/arm64 \
    apt-get -o Acquire::Retries=5 update \
 && apt-get -o Acquire::Retries=5 install --yes --no-install-recommends busybox-static iptables \
 && rm -rf /var/lib/apt/lists/* \
 && mv /usr/sbin/xtables-nft-multi /ubuntu \
 && tar --create --file=/idle.tar --directory=/usr bin/busybox \
 && for each in emulators amd64 arm64; do tar --create --file="/$each.tar" --directory="/of/$each" . || exit 1; done
# The name is the one of the image of GitHub, and the helper finds the user by it.
# hadolint ignore=DL3066
USER runner
