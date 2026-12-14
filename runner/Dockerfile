FROM golang:1.25-bookworm AS velactl-builder

WORKDIR /src/velactl
ARG GOPROXY
ARG GOSUMDB
COPY velactl/go.mod velactl/go.sum ./
RUN go mod download
COPY velactl/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/velactl .

FROM oven/bun:1-debian

WORKDIR /app
ENV DEBIAN_FRONTEND=noninteractive

RUN apt-get update \
  && apt-get install -y --no-install-recommends \
    ca-certificates \
    curl \
    tar \
    gzip \
    bash \
    docker-cli \
    python3 \
  && curl -fsSL https://dl.dagger.io/dagger/install.sh | DAGGER_VERSION=0.21.3 BIN_DIR=/usr/local/bin sh \
  && rm -rf /var/lib/apt/lists/* \
  && groupadd --system --gid 10001 vela \
  && useradd --system --uid 10001 --gid 10001 --create-home --home-dir /home/vela --shell /bin/bash vela

COPY runner/package.json ./
RUN bun install --production

COPY runner/package-runner.ts runner/repackage.ts runner/archive-extract.ts runner/windows-installer.ts runner/bun-env.d.ts runner/tsconfig.json ./
COPY runner/dagger ./dagger
COPY runner/fixtures/linux_package_packager.py ./fixtures/linux_package_packager.py

COPY --from=velactl-builder /out/velactl /opt/vela/bin/velactl
RUN chmod 0755 /opt/vela/bin/velactl \
  && chown -R vela:vela /app

ENV VELACTL_BINARY_PATH=/opt/vela/bin/velactl \
    PACKAGING_API_URL=http://host.docker.internal:8080

# Run as non-root user `vela` by default.
# Note: When mounting the host Docker socket (/var/run/docker.sock) for Dagger
# engine workflows, override the container user (for example via Nomad task
# `user = "root"` or a matching docker group GID) if the host socket is not
# writable by `vela`.
USER vela

CMD ["bun", "/app/package-runner.ts"]
