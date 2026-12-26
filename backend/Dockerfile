# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/omnicinema-hub ./cmd/hub

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S hub \
    && adduser -S -G hub -h /app hub \
    && mkdir -p /app/data \
    && chown -R hub:hub /app

COPY --from=build /out/omnicinema-hub /usr/local/bin/omnicinema-hub

USER hub
WORKDIR /app
EXPOSE 8080

ENV HUB_PORT=8080 \
    MANIFEST_PATH=/app/config/sources.manifest.json \
    CACHE_DB_PATH=/app/data/cache.db

ENTRYPOINT ["omnicinema-hub"]
