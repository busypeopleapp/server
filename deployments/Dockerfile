# Images of the API server, and of the SFU and the TURN server of calls, one
# target each:
#
# - server (the default, last): the API server, with goose and the
#   migrations to run before it, and mermaid-cli (mmdc) with Chromium to
#   draw the Mermaid diagrams of document exports;
# - sfu: the standalone SFU (cmd/sfu/README.md, "Standalone");
# - turn: the STUN/TURN server (cmd/turn/README.md).
#
# Built from the binaries `make image-binaries` writes to dist/image/<arch>
# (the CI's image-binaries job), for linux/amd64 and linux/arm64: static, with
# the version they were built with. TARGETARCH is the platform being built.
# The build args only label the images. Build from the repository root:
#
#   make generate image-binaries VERSION=v1.2.3
#   docker build -f deployments/Dockerfile --build-arg VERSION=v1.2.3 -t busypeople-server .
#   docker build -f deployments/Dockerfile --build-arg VERSION=v1.2.3 --target sfu -t busypeople-sfu .
#   docker build -f deployments/Dockerfile --build-arg VERSION=v1.2.3 --target turn -t busypeople-turn .

FROM debian:trixie-slim AS base

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --uid 10001 --home-dir /app --shell /usr/sbin/nologin busypeople
WORKDIR /app

FROM base AS sfu

ARG VERSION=dev
ARG REVISION=unknown
LABEL org.opencontainers.image.title="BusyPeople SFU" \
      org.opencontainers.image.description="The SFU media server of BusyPeople calls" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}"

ARG TARGETARCH
COPY dist/image/${TARGETARCH}/sfu /app/
COPY dist/image/licenses/third-party.txt /usr/share/licenses/busypeople/

USER busypeople
# Signaling (SFU_LISTEN). Media also needs the UDP range SFU_UDP_PORT_MIN to
# SFU_UDP_PORT_MAX (50000 to 50999 by default) published, or host networking.
EXPOSE 8090
ENTRYPOINT ["/app/sfu"]

FROM base AS turn

ARG VERSION=dev
ARG REVISION=unknown
LABEL org.opencontainers.image.title="BusyPeople TURN" \
      org.opencontainers.image.description="The STUN/TURN server of BusyPeople calls" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}"

ARG TARGETARCH
COPY dist/image/${TARGETARCH}/turn /app/
COPY dist/image/licenses/third-party.txt /usr/share/licenses/busypeople/

USER busypeople
# STUN and TURN on UDP and TCP (TURN_LISTEN), TURN over TLS (TURN_TLS_LISTEN,
# with a certificate). Relays also need the UDP range TURN_RELAY_PORT_MIN to
# TURN_RELAY_PORT_MAX (51000 to 51999 by default) published, or host
# networking.
EXPOSE 3478/udp 3478/tcp 5349/tcp
ENTRYPOINT ["/app/turn"]

# mermaid-cli, installed with the Node.js it runs on (Debian's is too old
# for it). Puppeteer doesn't download its browser: the server image has
# Debian's Chromium. The licence files stay (deployments/licenses/README.md).
FROM node:24-trixie-slim AS mermaid

ARG MERMAID_CLI_VERSION=12.2.0
ENV PUPPETEER_SKIP_DOWNLOAD=true
RUN npm install --global --omit=dev --prefix /opt/mermaid "@mermaid-js/mermaid-cli@${MERMAID_CLI_VERSION}" \
 && npm cache clean --force \
 && find /opt/mermaid \( -name '*.map' -o -name '*.d.ts' -o -name '*.d.mts' -o -name '*.md' \) -type f \
      ! -iname 'licen[cs]e*' ! -iname 'copying*' ! -iname 'notice*' -delete
COPY deployments/licenses /tmp/licenses
RUN /tmp/licenses/add_npm_licenses /opt/mermaid /tmp/licenses/npm

FROM base AS server

# Chromium and fonts for mermaid-cli. The mermaid package of the server runs
# `mmdc` from the PATH: /usr/local/bin/mmdc runs it with Debian's Chromium,
# without its sandbox (it needs user namespaces, which containers seldom
# allow; the container is the boundary), its profile and caches in /tmp (the
# root filesystem may be read-only) and no /dev/shm (small in containers).
RUN apt-get update \
 && apt-get install -y --no-install-recommends chromium fonts-liberation fonts-dejavu-core \
 && rm -rf /var/lib/apt/lists/*
COPY --from=mermaid /usr/local/bin/node /usr/local/bin/node
COPY --from=mermaid /usr/local/LICENSE /usr/share/licenses/busypeople/node.txt
COPY --from=mermaid /opt/mermaid /opt/mermaid
RUN mkdir -p /etc/mermaid \
 && printf '%s\n' '{"executablePath": "/usr/bin/chromium", "args": ["--no-sandbox", "--disable-dev-shm-usage"]}' \
      > /etc/mermaid/puppeteer.json \
 && printf '%s\n' '#!/bin/sh' \
      'export HOME=/tmp XDG_CONFIG_HOME=/tmp/.config XDG_CACHE_HOME=/tmp/.cache' \
      'exec /usr/local/bin/node /opt/mermaid/lib/node_modules/@mermaid-js/mermaid-cli/src/cli.js --puppeteerConfigFile /etc/mermaid/puppeteer.json "$@"' \
      > /usr/local/bin/mmdc \
 && chmod 755 /usr/local/bin/mmdc

ARG VERSION=dev
ARG REVISION=unknown
LABEL org.opencontainers.image.title="BusyPeople server" \
      org.opencontainers.image.description="The BusyPeople API server, with goose, the migrations and mermaid-cli" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}"

ARG TARGETARCH
COPY dist/image/${TARGETARCH}/server dist/image/${TARGETARCH}/goose /app/
COPY dist/image/licenses /usr/share/licenses/busypeople
COPY db/migrations /app/migrations

USER busypeople
EXPOSE 8000
ENTRYPOINT ["/app/server"]
