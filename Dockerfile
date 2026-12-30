# Stage 1: Build Web client & independent /bot-console MPA bundle into cmd/server/dist
FROM node:24-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: Build pure-Go single-binary server (zero CGO, embedded SQLite + WebRTC SFU + Web dist)
FROM golang:alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=web-builder /src/cmd/server/dist ./cmd/server/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/privatechat-server ./cmd/server

# Stage 3: Minimal production image
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -h /app privatechat
WORKDIR /app
COPY --from=go-builder /out/privatechat-server /app/privatechat-server
COPY config.example.yaml /app/config.example.yaml
RUN mkdir -p /app/data && chown -R privatechat:privatechat /app

USER privatechat
ENV PC_LISTEN=0.0.0.0:8090 \
    PC_DATA_DIR=/app/data \
    PC_ENABLE_WEB_CLIENT=true

EXPOSE 8090/tcp 8091/udp 8091/tcp
VOLUME ["/app/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8090/api/system/health || exit 1

ENTRYPOINT ["/app/privatechat-server"]
CMD ["-config", "/app/data/config.yaml"]
