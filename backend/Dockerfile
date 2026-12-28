# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/omnicinema-hub ./cmd/hub

# glibc runtime: the external Piper 1.9+ CLI used for new Russian voices is
# built against Ubuntu 24.04 (GLIBC >= 2.38, libstdc++6) and cannot run on
# Alpine/musl. The legacy embedded Piper remains available for offline use.
FROM ubuntu:24.04
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata libstdc++6 libgomp1 \
    && rm -rf /var/lib/apt/lists/* \
    && useradd -r -u 10001 -d /app -s /usr/sbin/nologin hub \
    && mkdir -p /app/data \
    && chown -R hub:hub /app

COPY --from=build /out/omnicinema-hub /usr/local/bin/omnicinema-hub

USER hub
WORKDIR /app
EXPOSE 8080

ENV HUB_PORT=8080 \
    MANIFEST_PATH=/app/config/sources.manifest.json \
    CACHE_DB_PATH=/app/data/cache.db \
    LOCALIZATION_DIR=/app/data/localization

ENTRYPOINT ["omnicinema-hub"]
