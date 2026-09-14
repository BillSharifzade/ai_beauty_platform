# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api && \
    go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata && \
    adduser -D -u 10001 app

WORKDIR /app

COPY --from=builder /out/api /app/api
# The background worker (digests, forecasts, lifecycle and price alerts) ships
# in the same image and runs as a second service: `command: ["/app/worker"]`.
COPY --from=builder /out/worker /app/worker
COPY internal/config/config.yaml /app/config.yaml

ENV CONFIG_PATH=/app/config.yaml

# Guide uploads. The directory is created here, owned by the api user, so the
# named volume compose mounts at /data inherits that ownership on first use.
RUN mkdir -p /data/files && chown -R app:app /data

USER app

EXPOSE 8510

CMD ["/app/api"]