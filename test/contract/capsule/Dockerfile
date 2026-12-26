# What a job runs in, with the iptables of Ubuntu's own package put away: at /ubuntu,
# and by its name nowhere, so that the Docker inside has only the one that it is given.
# Its version is the one that Ubuntu gives today. busybox needs no library, so a file
# of it alone is an image for the Docker inside, which can ask no registry.
FROM ghcr.io/actions/actions-runner:2.339.1@sha256:c42d2486c3e48af611257202bf1616cceaa916d5b56d5a1c84a5a138d206e84f
USER 0
RUN apt-get -o Acquire::Retries=5 update \
 && apt-get -o Acquire::Retries=5 install --yes --no-install-recommends busybox-static iptables \
 && rm -rf /var/lib/apt/lists/* \
 && mv /usr/sbin/xtables-nft-multi /ubuntu \
 && tar --create --file=/idle.tar --directory=/usr bin/busybox
# The name is the one of the image of GitHub, and the helper finds the user by it.
# hadolint ignore=DL3066
USER runner
