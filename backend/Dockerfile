# syntax=docker/dockerfile:1

# Build stage
FROM --platform=$BUILDPLATFORM golang:1.27.0-alpine AS builder

# Install build dependencies
RUN apk add --no-cache git ca-certificates tzdata

WORKDIR /app

# Copy go mod files first for better layer caching
COPY go.mod go.sum ./

# The builder image matches the go directive in go.mod, so no toolchain download
# is needed. 'local' keeps the build hermetic: if go.mod is ever bumped past the
# base image, the build fails with a clear error instead of quietly downloading a
# different toolchain mid-build.
ENV GOTOOLCHAIN=local
# Into this layer, which depends only on go.mod and go.sum, so the layer cache
# reuses it until the dependencies change. The build below must not mount a
# cache over /go/pkg/mod: an empty mount would hide these modules, and the build
# would download every one of them again.
RUN go mod download

# Copy source code
COPY . .

# Build arguments for cross-compilation
ARG TARGETOS
ARG TARGETARCH
# The version the API reports unless API_VERSION overrides it. Unset, the
# binaries report "dev".
ARG VERSION=

# Build all binaries
# CGO_ENABLED=0 ensures static binaries
# One go build for all seven, so the packages they share compile once and in
# parallel. With several packages, -o names each binary after its directory;
# cli is the one that ships under another name.
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -ldflags="-w -s -X launchbay/internal/buildinfo.stamp=${VERSION}" -o bin/ \
        ./cmd/api \
        ./cmd/satellite \
        ./cmd/worker \
        ./cmd/seeder \
        ./cmd/dimensions \
        ./cmd/cli \
        ./cmd/init \
    && mv bin/cli bin/launchbay-cli

# Runtime stage, shared by both final images below so they cannot drift
FROM alpine:3.20 AS runtime

RUN apk add --no-cache ca-certificates tzdata

EXPOSE 8080

# Default to API, override with command/args
CMD ["api", "serve"]

# CI image: the backend binaries the CI backend job compiled with a warm Go
# build cache, passed in as the named build context "binaries". Compiling
# inside Docker starts from an empty build cache on every CI runner, which took
# over three minutes whenever any Go source changed. Build with
#   docker buildx build --target ci --build-context binaries=<dir> backend
# --chmod so the binaries are executable whatever mode they arrive with.
FROM runtime AS ci
COPY --from=binaries --chmod=0755 \
    api satellite worker seeder dimensions launchbay-cli init \
    /usr/local/bin/

# Default image, built from source: a plain `docker build backend` needs
# nothing else. Last, so it stays the target when none is given.
FROM runtime

# Copy all binaries
COPY --from=builder /app/bin/api /usr/local/bin/api
COPY --from=builder /app/bin/satellite /usr/local/bin/satellite
COPY --from=builder /app/bin/worker /usr/local/bin/worker
COPY --from=builder /app/bin/seeder /usr/local/bin/seeder
COPY --from=builder /app/bin/dimensions /usr/local/bin/dimensions
COPY --from=builder /app/bin/launchbay-cli /usr/local/bin/launchbay-cli
COPY --from=builder /app/bin/init /usr/local/bin/init
