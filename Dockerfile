# The environment image: what the projects need to build and test, for the
# bots' sessions and for CI alike. It has Go, Node.js, git, ripgrep, the
# Docker CLI, and the system libraries of the browsers the e2e tests and
# the apps drive; the browsers themselves are the desktop framework's to
# download, into its cache. The agents are not in it: the harness mounts
# their pinned builds into each session.
#
# CI tags it with the first 12 hex digits of this file's SHA-256 and pushes
# it to ghcr.io/michaelckearney/monorepo when that tag is missing, and the
# harness pulls the same tag. So it is built with no context, and must not
# COPY files from the repo.
#
# Containers run as whatever user starts them: HOME, and everything under
# it, is writable by anyone. The VOLUMEs are the caches: the harness keeps
# each on the host, shared by every session, and CI keeps them between runs.
FROM golang:1.26-bookworm AS go
FROM node:24-bookworm-slim AS node
FROM docker:28-cli AS docker

FROM ubuntu:24.04
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl ffmpeg fonts-dejavu-core git procps ripgrep unzip xz-utils \
 && rm -rf /var/lib/apt/lists/*
COPY --from=go /usr/local/go /usr/local/go
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/lib/node_modules /usr/local/lib/node_modules
# CI runs the harness's story in this image, and it starts containers on
# the host's Docker.
COPY --from=docker /usr/local/bin/docker /usr/local/bin/docker
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
 && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx

# The WebKit the e2e tests open pages in, and the Chromium the apps run
# services' tools in, need these.
RUN npx -y playwright@1.62 install-deps webkit chromium \
 && rm -rf /var/lib/apt/lists/* /root/.npm

ENV HOME=/home/harness \
    GOPATH=/home/harness/go \
    GOTOOLCHAIN=local \
    PATH=/home/harness/go/bin:/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
RUN mkdir -p /home/harness/go/bin /home/harness/go/pkg/mod /home/harness/.cache /home/harness/.npm /home/harness/.harness \
 && chmod -R 1777 /home/harness

# Go's modules and builds, npm's packages, and the desktop framework's
# cache (its tools, browsers and dependencies, in ~/.harness/desktop).
VOLUME ["/home/harness/go/pkg/mod", "/home/harness/.cache", "/home/harness/.npm", "/home/harness/.harness"]
WORKDIR /work
