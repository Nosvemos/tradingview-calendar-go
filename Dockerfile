# syntax=docker/dockerfile:1
# Multi-stage build for tvcalendar + tv-notifier
# The builder runs on the host platform and cross-compiles, so multi-arch builds stay fast.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH
RUN go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/tvcalendar ./cmd/tvcalendar \
 && go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/tv-notifier ./cmd/tv-notifier

# Minimal runtime image, runs as an unprivileged user
FROM alpine:3.22

LABEL org.opencontainers.image.source="https://github.com/Nosvemos/tradingview-calendar-go" \
      org.opencontainers.image.description="TradingView economic calendar: CLI, REST/SSE/WebSocket server and MetaTrader bridge"

RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -H -u 10001 app \
 && mkdir -p /app/data && chown app /app/data

WORKDIR /app
USER app

COPY --from=builder /out/tvcalendar /usr/local/bin/tvcalendar
COPY --from=builder /out/tv-notifier /usr/local/bin/tv-notifier

EXPOSE 8080

ENTRYPOINT ["tvcalendar"]
CMD ["serve", "--port", "8080"]
