# One binary on a minimal base (PRD 32.11.2):  docker build -t platform .
#
# The event store (DuckDB) needs cgo, and its prebuilt library is compiled with GCC 13. The binary
# is built in manylinux_2_28 (AlmaLinux 8, glibc 2.28, a modern GCC toolset that links the newer
# C++ parts in statically), so it runs on any Linux from 2018 on: Debian 10+, Ubuntu 20.04+,
# RHEL and Rocky 8+, Amazon Linux 2023. Releases build the same way on native runners and use
# Dockerfile.release; this file is for building an image yourself (arm64 builds under emulation).

# ── the UI ───────────────────────────────────────────────
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS ui
WORKDIR /src
COPY package.json package-lock.json tsconfig*.json ./
COPY packages packages
COPY apps apps
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY scripts/compress-web.mjs scripts/
RUN mkdir -p web && npm run build:web

# ── the binary ───────────────────────────────────────────
FROM quay.io/pypa/manylinux_2_28_x86_64 AS build-amd64
FROM quay.io/pypa/manylinux_2_28_aarch64 AS build-arm64
FROM build-${TARGETARCH} AS bin
ARG TARGETARCH
ARG GO_VERSION=1.27.4
ARG VERSION=0.1.0-dev
ARG COMMIT=unknown
ARG BUILT=unknown
RUN curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-${TARGETARCH}.tar.gz" | tar -C /usr/local -xz
ENV PATH=/usr/local/go/bin:$PATH CGO_ENABLED=1
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
COPY integrations integrations
COPY web/embed.go web/
COPY --from=ui /src/web/dist web/dist
RUN go build -trimpath \
      -ldflags "-s -w -X main.version=$VERSION -X main.commit=$COMMIT -X main.built=$BUILT -extldflags '-static-libgcc'" \
      -o /out/platform ./cmd/platform \
    && mkdir -p /out/data

# ── the image ────────────────────────────────────────────
# distroless "cc": glibc, libstdc++, CA certificates and timezone data, nothing else
FROM gcr.io/distroless/cc-debian12:nonroot
COPY --from=bin /out/platform /platform
COPY --from=bin --chown=nonroot:nonroot /out/data /data
VOLUME /data
# 8000: plain HTTP behind a proxy (Coolify, Traefik); 80 and 443: built-in HTTPS with --domain
EXPOSE 8000 80 443
ENV PLATFORM_DATA_DIR=/data PLATFORM_ADDR=:8000
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s CMD ["/platform", "health"]
ENTRYPOINT ["/platform", "serve"]
