# Floci plus agent-cli-adapters, Claude Code and the Codex CLI in one image.
# Build it from the repository root:
#
#   docker build -f docker/Dockerfile --build-arg FLOCI_IMAGE=docker.io/floci/floci:2.7.0 -t floci-cli .
#
# Steps, sign-in and settings: docs/guide/guide-container.md.
# What the image contains: docs/spec/container.md.

ARG FLOCI_IMAGE

# Stage 1: the adapter, built from this repository's source.
FROM golang:1.27 AS adapter
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG ADAPTER_VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${ADAPTER_VERSION}" \
      -o /out/agent-cli-adapters ./cmd/agent-cli-adapters

# Stage 2: both CLIs from their official sources. The Claude Code installer
# picks a build for the glibc here, and Floci's images have glibc too.
FROM ubuntu:24.04 AS clis
RUN apt-get update \
 && apt-get install -y --no-install-recommends bash ca-certificates curl \
 && rm -rf /var/lib/apt/lists/*

# The SHA-256 values are the linux-x64 and linux-arm64 checksums in
# https://downloads.claude.ai/claude-code-releases/<version>/manifest.json;
# change them together with the version.
ARG CLAUDE_CODE_VERSION=2.1.337
ARG CLAUDE_CODE_SHA256_AMD64=e102f5752019657477a0f39f9c8eed2bab7bf99e6adbbe4be10f939a8990e282
ARG CLAUDE_CODE_SHA256_ARM64=1159d8c5981163c3c988f8f543f0314ae2decee19d9c97926bad203ce93fb5ca
ARG TARGETARCH
RUN set -eu; \
    case "${TARGETARCH}" in \
      amd64) sum="${CLAUDE_CODE_SHA256_AMD64}" ;; \
      arm64) sum="${CLAUDE_CODE_SHA256_ARM64}" ;; \
      *) echo "no Claude Code build for architecture ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    curl -fsSL https://claude.ai/install.sh -o /tmp/claude-install.sh; \
    bash /tmp/claude-install.sh "${CLAUDE_CODE_VERSION}"; \
    binary="/root/.local/share/claude/versions/${CLAUDE_CODE_VERSION}"; \
    echo "${sum}  ${binary}" | sha256sum -c -; \
    install -D -m 0755 "${binary}" /out/bin/claude

# The SHA-256 values are GitHub's digests of the release assets for CODEX_VERSION;
# change them together with the version.
ARG CODEX_VERSION=0.170.0
ARG CODEX_SHA256_AMD64=d054916ccd28a53820376b8d2f7c875184ca8f40fcd44bbabeb8ee240ce247f5
ARG CODEX_SHA256_ARM64=0da6b061f6b5223901a5a73e841bd1466596e2ef620d68823360febed2ff7ebc
RUN set -eu; \
    case "${TARGETARCH}" in \
      amd64) triple=x86_64; sum="${CODEX_SHA256_AMD64}" ;; \
      arm64) triple=aarch64; sum="${CODEX_SHA256_ARM64}" ;; \
      *) echo "no Codex CLI build for architecture ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    curl -fsSL -o /tmp/codex.tar.gz \
      "https://github.com/openai/codex/releases/download/rust-v${CODEX_VERSION}/codex-${triple}-unknown-linux-musl.tar.gz"; \
    echo "${sum}  /tmp/codex.tar.gz" | sha256sum -c -; \
    tar -xzf /tmp/codex.tar.gz -C /tmp; \
    install -D -m 0755 "/tmp/codex-${triple}-unknown-linux-musl" /out/bin/codex

# Empty sign-in folders, only their owner can enter them. A new named volume
# mounted on /app/cli-logins takes their owner and mode, so Floci's user
# (uid 1001) can write the sign-in there and other users cannot read it.
RUN mkdir -p -m 0700 /out/cli-logins/claude /out/cli-logins/codex

# Stage 3: Floci with the three programs. Only COPY, ENV and VOLUME here, so any
# Floci image works as the base, with or without a shell or package manager.
# The CA certificates are for Codex, which reads the system's: Floci's published
# image has none, and without them every Codex request fails. Claude Code has its own.
FROM ${FLOCI_IMAGE}
COPY --from=adapter /out/agent-cli-adapters /usr/local/bin/agent-cli-adapters
COPY --from=clis /out/bin/ /usr/local/bin/
COPY --from=clis --chown=1001:0 /out/cli-logins/ /app/cli-logins/
COPY --from=clis /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt

# Floci passes only an allowlist of variables to the adapter, so the adapter
# finds the sign-in folders through its flags. The other variables are for
# commands run by hand in the container, such as signing in.
ENV FLOCI_SERVICES_BEDROCK_RUNTIME_BACKEND=cli \
    FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_COMMAND=/usr/local/bin/agent-cli-adapters \
    FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_ARGS=claude,--claude-config-dir,/app/cli-logins/claude \
    CLAUDE_CONFIG_DIR=/app/cli-logins/claude \
    CODEX_HOME=/app/cli-logins/codex \
    DISABLE_AUTOUPDATER=1

VOLUME /app/cli-logins
