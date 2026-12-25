# The image of a job with the iptables of Ubuntu's own package beside, for the
# comparison of the rules that each of the two writes. Its version is told and
# not chosen: what is compared is what Ubuntu gives today.
ARG RUNNER
FROM ${RUNNER}
USER root
RUN ["apt-get", "update"]
RUN ["apt-get", "install", "--yes", "--no-install-recommends", "iptables"]
USER runner
