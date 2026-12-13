FROM golang:1.25-bookworm AS builder

WORKDIR /src/conductor
ARG GOPROXY
ARG GOSUMDB
COPY conductor/go.mod conductor/go.sum ./
RUN go mod download
COPY conductor/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/conductor ./cmd/server

FROM debian:bookworm-slim

ENV DEBIAN_FRONTEND=noninteractive

RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates curl \
  && rm -rf /var/lib/apt/lists/* \
  && groupadd --system vela \
  && useradd --system --gid vela --home-dir /app --shell /usr/sbin/nologin vela

WORKDIR /app
COPY --from=builder /out/conductor /usr/local/bin/conductor
COPY --chown=vela:vela products /app/products
RUN chmod 0755 /usr/local/bin/conductor \
  && mkdir -p /app/data \
  && chown -R vela:vela /app/data

ENV PORT=8080 \
    PRODUCTS_DIR=/app/products \
    DATA_DIR=/app/data

USER vela
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["sh", "-c", "curl -fsS http://127.0.0.1:${PORT:-8080}/api/health >/dev/null || exit 1"]

CMD ["/usr/local/bin/conductor"]
