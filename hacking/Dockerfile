# Build stage
FROM golang:1.27.0-alpine AS builder

# Install build dependencies
RUN apk add --no-cache git ca-certificates

WORKDIR /build

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build for the platform being built for, not a hardcoded one. BuildKit sets
# TARGETARCH automatically; on an arm64 host that means arm64, which is what the
# local k3d nodes run. Hardcoding amd64 here produced binaries that could not
# exec on an Apple Silicon cluster.
ARG TARGETARCH
# The version the binaries report, stamped as CI stamps it, for example with
# what autoversion calculates; unset, they report "dev".
ARG VERSION=
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -ldflags="-w -s -X launchbay/internal/buildinfo.stamp=${VERSION}" -o /build/api ./cmd/api
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -ldflags="-w -s -X launchbay/internal/buildinfo.stamp=${VERSION}" -o /build/worker ./cmd/worker
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -ldflags="-w -s -X launchbay/internal/buildinfo.stamp=${VERSION}" -o /build/seeder ./cmd/seeder
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -ldflags="-w -s -X launchbay/internal/buildinfo.stamp=${VERSION}" -o /build/satellite ./cmd/satellite

# Runtime stage
FROM alpine:latest

# Install runtime dependencies
RUN apk --no-cache add ca-certificates tzdata

WORKDIR /app

# Copy all binaries from builder
COPY --from=builder /build/api /app/api
COPY --from=builder /build/worker /app/worker
COPY --from=builder /build/seeder /app/seeder
COPY --from=builder /build/satellite /app/satellite

# Create non-root user
RUN addgroup -g 1000 appuser && \
    adduser -D -u 1000 -G appuser appuser && \
    chown -R appuser:appuser /app

USER appuser

# Default to API (can be overridden in k8s deployments)
CMD ["/app/api"]
