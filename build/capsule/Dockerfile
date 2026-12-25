# The outer capsule image: one container holding the runner, dockerd and
# every inner container a job launches, so one cgroup carries the whole
# job. The base is GitHub's runner image, which brings the runner and the
# whole static engine that GitHub released it with.
#
# This line is the only place that names the base, and it decides the
# version of both. The digest is what the build takes: a tag can move,
# and would put unreviewed bytes inside a privileged container.
#
# It has to follow the releases of the runner: this one does not update
# itself, and GitHub gives no job to a runner that is too far behind.
# https://docs.github.com/en/actions/reference/runners/self-hosted-runners
FROM ghcr.io/actions/actions-runner:2.337.0@sha256:e5496277be5d09bc968b3d64911b74e219ac4a3f2edce956a3ecf9271bea1ef4

# Root both to install the packages below and to keep it at runtime: the
# supervisor is PID 1 and needs root to boot the inner dockerd. It drops
# the runner to uid 1001 itself, which the image's last USER cannot say.
#
# Numeric, because a name has to resolve against the image's passwd and
# uid 0 never does.
# hadolint ignore=DL3002
USER 0

# iptables serves both the inner dockerd and this image's gateway mode;
# iproute2 serves the route initializer and the host discovery probe.
RUN apt-get update \
 && apt-get install -y --no-install-recommends iptables uidmap iproute2 \
 && rm -rf /var/lib/apt/lists/*

# Compiled before the image, by `go run ./build`.
ARG TARGETARCH
COPY dist/linux/${TARGETARCH}/capsule-supervisor /usr/local/bin/capsule-supervisor

# dockerd's data root must be a volume: overlayfs cannot stack on the
# container's own overlayfs. The controller mounts a fresh volume per
# job, which is also what guarantees no image, layer, build cache or
# runner bootstrap state survives to the next job.
VOLUME /var/lib/docker

# The control surface, delivered JIT bundle, and runner configuration files
# live on tmpfs declared by the controller (--tmpfs /run/runpool).

# The supervisor is PID 1: it boots dockerd, proves readiness, waits for
# the start authorization, runs the runner as uid 1001, propagates
# signals and reaps everything.
ENTRYPOINT ["/usr/local/bin/capsule-supervisor"]
