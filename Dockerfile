# The one image of Runpool: the controller, the helper that it puts beside a job, and
# the static iptables that both use. `go run ./tools/build image` compiles them first
# and gathers their licences, so nothing is compiled here and no compiler is inside.
#
# The base has no shell and no package manager: beside our files there are the
# certificates of the public authorities, the time zones and the names of the users.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG TARGETARCH
COPY dist/linux/${TARGETARCH}/runpool dist/linux/${TARGETARCH}/runpool-helper /
COPY dist/linux/${TARGETARCH}/runpool-tools /runpool-tools
COPY dist/linux/${TARGETARCH}/licences /licences

# The base has a user with no rights, and the controller needs root: the group of
# Docker's socket differs between machines, and who may write to that socket is root
# on its machine already. What the container itself may do is limited where it is
# started. The user is a number because a name has to be found in the image.
# hadolint ignore=DL3002
USER 0
ENTRYPOINT ["/runpool"]
CMD ["serve"]
