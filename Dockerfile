# Get version from git tag or use default
ARG APP_VERSION="unknown"

# Build container for the application.
# Eases up the process of building for different target architectures.
# Pinned by digest for reproducible builds and supply chain security
# To update: docker pull golang:1.27.4-alpine && docker inspect --format='{{index .RepoDigests 0}}' golang:1.27.4-alpine
FROM docker.io/golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS builder

ARG APP=recipes-manager
ARG APP_VERSION

# Install build dependencies
RUN apk add --no-cache make git ca-certificates

COPY . /build
WORKDIR /build

# build the app binary
RUN make release APP_OUTPUT=${APP}

# Final production image
# Pinned by digest for reproducible builds and supply chain security
# To update: docker pull alpine:3.25 && docker inspect --format='{{index .RepoDigests 0}}' alpine:3.25
FROM docker.io/alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc

ARG APP=recipes-manager
ARG APP_VERSION
ENV GIN_MODE=release

# Metadata for production stage
LABEL maintainer="Beate Ottenwaelder <ottenwbe.public@gmail.com>" \
      description="Recipes Manager - Production container" \
      version="${APP_VERSION}" \
      stage="production"

# Create non-root user and group for security
RUN addgroup -S appgroup && adduser -S appuser -G appgroup

# Install runtime dependencies
RUN apk add --no-cache ca-certificates tzdata dumb-init wget

# Create application directories
RUN mkdir -p /app && mkdir -p /etc/recipes-manager && \
    chown appuser:appgroup /app /etc/recipes-manager

# Copy the app binary to /app
COPY --from=builder --chown=appuser:appgroup /build/${APP} /app/recipes-manager

# Make port 8080 available to the world outside this container
EXPOSE 8080/tcp

# Security: Run as non-root user
USER appuser:appgroup

# Health check
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget --no-verbose --tries=1 --spider http://localhost:8080/health || exit 1

# Use dumb-init as PID 1 to handle signals properly
ENTRYPOINT ["dumb-init", "--"]
CMD ["/app/recipes-manager"]
