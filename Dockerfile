# Stage 1: Build React + Vite frontend
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend-builder
WORKDIR /app/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: Build static Go binary (pure Go SQLite, CGO disabled)
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS backend-builder
ARG TARGETOS
ARG TARGETARCH
ARG APP_VERSION=v1.0.0
WORKDIR /app
COPY go.mod go.sum* ./
RUN go mod download || true
COPY . .
COPY --from=frontend-builder /app/web/dist ./internal/webui/dist
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w -X github.com/feimao999/nastool-remake/internal/config.Version=${APP_VERSION}" \
    -o /out/nastool-remake ./cmd/server

# Stage 3: Minimal production runtime
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata ffmpeg
ENV TZ=Asia/Shanghai \
    PORT=3000 \
    DATA_DIR=/config \
    DISABLE_LOCAL_LOGIN=false
WORKDIR /app
COPY --from=backend-builder /out/nastool-remake /usr/local/bin/nastool-remake
VOLUME ["/config"]
EXPOSE 3000
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:${PORT}/api/health >/dev/null || exit 1
ENTRYPOINT ["/usr/local/bin/nastool-remake"]
