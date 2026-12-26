# The one image of the skeleton: the controller, the program that goes beside a
# job, and the static iptables. Nothing is compiled here: the folder that this
# is built from holds the finished files alone.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY runpool runpool-helper stand-in /
COPY runpool-tools /runpool-tools
ENTRYPOINT ["/runpool"]
