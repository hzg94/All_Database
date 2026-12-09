# syntax=docker/dockerfile:1

# ------------------------------------------------------------------------------
# Stage 1: Build React + Vite frontend
# ------------------------------------------------------------------------------
FROM --platform=$BUILDPLATFORM oven/bun:1-alpine AS web-builder

WORKDIR /src/web

COPY web/package.json web/bun.lock ./
RUN --mount=type=cache,target=/root/.bun/install/cache \
    bun install --frozen-lockfile

COPY web/ ./
RUN bun run --bun build

# ------------------------------------------------------------------------------
# Stage 2: Build Go backend with native SQLite3 (CGO + WAL)
# ------------------------------------------------------------------------------
FROM golang:1.24-bookworm AS go-builder

RUN apt-get update && apt-get install -y --no-install-recommends \
    libsqlite3-dev \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /src

COPY go.mod go.sum* ./
RUN if [ -f go.sum ]; then go mod download; fi

COPY cmd/ ./cmd/
COPY internal/ ./internal/

RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/jumai ./cmd/jumai

# ------------------------------------------------------------------------------
# Stage 3: Production runtime image
# ------------------------------------------------------------------------------
FROM debian:bookworm-slim AS runtime

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    curl \
    libsqlite3-0 \
    tzdata \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app

COPY --from=go-builder /out/jumai /app/jumai
COPY --from=web-builder /src/web/dist /app/web/dist
COPY --from=web-builder /src/web/public/posters /app/defaults/posters
COPY docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh

RUN chmod +x /usr/local/bin/docker-entrypoint.sh \
    && mkdir -p /app/data /app/data/posters /media

ENV JUMAI_ADDR=":8080" \
    JUMAI_DATA_DIR="/app/data" \
    JUMAI_WEB_DIST="/app/web/dist" \
    JUMAI_POSTERS_DIR="/app/data/posters" \
    TZ="Asia/Shanghai"

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD sh -c 'port="${JUMAI_ADDR##*:}"; curl -fsS --noproxy "*" "http://127.0.0.1:${port:-8080}/api/v3/healthz" || exit 1'

ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
