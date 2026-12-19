ARG GO_IMAGE=golang:1.26-alpine
FROM ${GO_IMAGE} AS backend-build

ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=$GOPROXY

WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go mod download

COPY backend ./
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/bashart-server ./cmd/server

FROM alpine:3.22

RUN apk add --no-cache ca-certificates tzdata wget ffmpeg \
    && addgroup -S app \
    && adduser -S app -G app

WORKDIR /app
ENV BASHART_HTTP_ADDR=:8080
ENV BASHART_STORAGE_LOCAL_ROOT=/data/objects

RUN mkdir -p /data/objects && chown -R app:app /data
COPY --from=backend-build /out/bashart-server /usr/local/bin/bashart-server

USER app
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=10 \
    CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1
CMD ["bashart-server"]
