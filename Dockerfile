# syntax=docker/dockerfile:1

# ---------- 构建阶段 ----------
FROM golang:1.26-alpine AS build
WORKDIR /src

# 纯 Go 构建（modernc.org/sqlite 不需要 CGO），先单独拷贝依赖清单以复用缓存
COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=0.1.0
RUN CGO_ENABLED=0 GOOS=linux go build \
      -trimpath \
      -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/komga-lite ./cmd/komga-lite

# ---------- 运行阶段 ----------
FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata

COPY --from=build /out/komga-lite /usr/local/bin/komga-lite

ENV PORT=25600 \
    HOST= \
    DATA_DIR=/data \
    LIBRARY_DIR=/comics \
    LIBRARY_NAME=漫画库 \
    AUTO_LIBRARY=true \
    SCAN_ON_STARTUP=true \
    SCAN_INTERVAL_MINUTES=0 \
    TZ=Asia/Shanghai

RUN mkdir -p /data /comics

VOLUME ["/data", "/comics"]
EXPOSE 25600

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:25600/api/v1/health || exit 1

ENTRYPOINT ["komga-lite"]
