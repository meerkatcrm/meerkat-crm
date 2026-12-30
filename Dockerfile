# Meerkat CRM - All-in-one image
#
# One Go binary serves the React bundle, the API, CardDAV and /health.
#
# Build context is the repository root:
#   docker build -t meerkat-crm .

# =============================================================================
# Stage 1: Build the Go backend (cross-compiled, CGO disabled - pure-Go SQLite)
# =============================================================================
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS backend-builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /app

# Copy go mod files first for better caching
COPY backend/go.mod backend/go.sum ./
RUN go mod download

# Copy backend source code
COPY backend/ .

# Build the application (glebarez/sqlite is pure Go: no CGO, i.e. without QEMU).
#
# -tags nodynamic: gen2brain/heic would otherwise link purego to dlopen a system
# libheif, which makes the binary dynamically linked even with CGO disabled. A
# cross-compiled one (the arm64 image is built on amd64) then asks for the glibc
# loader, which Alpine does not have, and the container dies with
# "su-exec: /app/meerkat: No such file or directory". With the tag, HEIC is
# decoded by the embedded WASM build alone and the binary is static.
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -tags nodynamic -o meerkat .

# Fail the build if the binary names an ELF interpreter, i.e. is not static.
# The image is only ever run for the build host's platform in CI, so nothing
# else would notice a binary that cannot start on the other one.
RUN if strings meerkat | grep -qE '/ld-(linux|musl)-[a-z0-9_-]+\.so'; then \
        echo "meerkat is dynamically linked; it must be a static binary" >&2; exit 1; \
    fi

# =============================================================================
# Stage 2: Build the React frontend (same-origin API, served by the Go binary)
# =============================================================================
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend-builder

WORKDIR /app

# Copy package files first for better caching
COPY frontend/package.json frontend/yarn.lock* frontend/package-lock.json* ./

# Install dependencies
RUN if [ -f yarn.lock ]; then yarn install --frozen-lockfile; \
    elif [ -f package-lock.json ]; then npm ci; \
    else npm install; fi

# Copy frontend source code
COPY frontend/ .

# The API is same-origin: the binary below answers /api/ itself. Must stay empty so the
# bundle uses relative URLs.
ENV REACT_APP_API_URL=""

RUN if [ -f yarn.lock ]; then yarn build; else npm run build; fi

# =============================================================================
# Stage 3: Runtime - the one process, listening on PORT
# =============================================================================
FROM alpine:3.24 AS runtime

# The upgrade installs security fixes that are newer than the base image. The
# release build never takes this stage from its cache, so it always gets them.
# A local build does: add `--no-cache-filter runtime` to get the current ones.
#
# su-exec lets the entrypoint drop from root to PUID:PGID.
# No sqlite package needed - the backend uses a pure-Go SQLite driver.
RUN apk upgrade --no-cache && apk add --no-cache \
    ca-certificates \
    tzdata \
    su-exec

WORKDIR /app

# Owned by the default PUID:PGID, so a named volume mounted here starts out
# writable for a container that is started as that user and skips the chown.
RUN mkdir -p /app/data /app/static/photos && chown -R 1001:1001 /app/data /app/static

COPY --from=backend-builder /app/meerkat /app/meerkat
COPY --from=frontend-builder /app/build /app/frontend
COPY docker/entrypoint.sh /app/entrypoint.sh

ENV PORT=8080
ENV SQLITE_DB_PATH=/app/data/meerkat.db
ENV PROFILE_PHOTO_DIR=/app/static/photos
ENV FRONTEND_DIR=/app/frontend
ENV GIN_MODE=release
# Keeps /metrics, when METRICS_ENABLED turns it on, off the published port
ENV METRICS_ADDR=:8081

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=10s --start-period=10s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://127.0.0.1:8080/health || exit 1

# Starts as root only to fix the ownership of the data directories, then runs
# Meerkat as PUID:PGID (see docker/entrypoint.sh)
ENTRYPOINT ["/app/entrypoint.sh"]
CMD ["/app/meerkat"]
