# syntax=docker/dockerfile:1
# SPDX-License-Identifier: AGPL-3.0-only
#
# One image: the Go server and the static build of the web vault, served on
# the same origin. The web vault is built here from web/.
#
# EDITION picks the edition (US-SH2.3.1 AC3):
#
#   ee    (default) the official image: this repository (AGPL-3.0-only) plus
#         the license checker of github.com/melaio/vault-server-ee, under its
#         own commercial license, at the fixed tag EE_VERSION. Its source is
#         the "ee" build context:
#           docker build --build-context ee=../melaio-vault-server-ee -t ghcr.io/melaio/vault-server .
#
#   core  this repository alone, AGPL-3.0-only, free plan of 5 users:
#           docker build --build-arg EDITION=core -t ghcr.io/melaio/vault-server .
#
# GO_TAGS=dev builds a dev image, whose endpoints send X-Api-Id.

ARG GO_VERSION=1.25
ARG NODE_VERSION=22
# The edition of the image: ee (default, official) or core.
ARG EDITION=ee

# --- web vault ---------------------------------------------------------------
FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-alpine AS web
WORKDIR /src
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN corepack enable && pnpm install --frozen-lockfile
COPY web ./
# Same origin: the web vault calls /api on the server that serves it.
RUN VITE_API_BASE='' pnpm build && test -f dist/index.html

# --- server, dependencies ----------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS server-deps
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
# The ee edition's module file and overlay (US-SH2.3.1). go.mod never names
# the EE module, so `go build ./...` and `go mod tidy` here stay free of it.
COPY go.ee.mod go.ee.overlay.json ./
COPY cmd ./cmd
COPY internal ./internal

# --- server, core edition (AGPL-3.0-only, no EE module) ----------------------
FROM server-deps AS server-core
ARG TARGETOS TARGETARCH
ARG GO_TAGS=
# The release version, reported by GET /api/server/info (API-SERVER-INFO).
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X github.com/melaio/vault-server/internal/version.Version=${VERSION}" -tags "$GO_TAGS" -o /out/vault-server ./cmd/vault-server \
 && mkdir -p /out/data

# --- server, ee edition (the official image) ---------------------------------
FROM server-deps AS server-ee
ARG TARGETOS TARGETARCH
ARG GO_TAGS=
ARG VERSION=dev
# The fixed tag of the EE module: the "ee" build context must be that tag's
# checkout (release.yml checks it out).
ARG EE_VERSION=v0.1.0
COPY --from=ee /go.mod ./vault-server-ee/go.mod
COPY --from=ee /checker ./vault-server-ee/checker
RUN cp go.sum go.ee.sum \
 && go mod edit -modfile=go.ee.mod -require=github.com/melaio/vault-server-ee@${EE_VERSION} \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -overlay=go.ee.overlay.json -modfile=go.ee.mod -tags "ee ${GO_TAGS}" -trimpath -ldflags="-s -w -X github.com/melaio/vault-server/internal/version.Version=${VERSION}" -o /out/vault-server ./cmd/vault-server \
 && mkdir -p /out/data

# --- the chosen edition -------------------------------------------------------
FROM server-${EDITION} AS server

# --- runtime -----------------------------------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.source="https://github.com/melaio/vault-server" \
      org.opencontainers.image.licenses="AGPL-3.0-only" \
      org.opencontainers.image.title="Melaio Vault Server"
WORKDIR /app
COPY --from=server /out/vault-server /app/vault-server
COPY --from=web /src/dist /app/web/dist
# /data belongs to the nonroot user, so a new volume does too.
COPY --from=server --chown=65532:65532 /out/data /data
USER 65532:65532
VOLUME /data
EXPOSE 8080
STOPSIGNAL SIGTERM
ENTRYPOINT ["/app/vault-server"]
CMD ["serve"]
