FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS builder

ARG TARGETOS
ARG TARGETARCH
# Version reported by -version; release-docker.sh passes the image tag.
ARG VERSION=dev

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 \
    GOOS=$TARGETOS \
    GOARCH=$TARGETARCH \
    go build -ldflags "-X main.version=${VERSION}" -o modbus-exporter ./cmd/modbus-exporter

FROM alpine:3.25
RUN apk add --no-cache ca-certificates
COPY --from=builder /src/modbus-exporter /usr/local/bin/modbus-exporter

# The exporter only reads its config file, listens on an unprivileged port (9105)
# and opens outbound Modbus TCP connections, so it needs no root privileges.
# Numeric UID/GID (Alpine's "nobody") so runtimes can verify it is non-root.
USER 65534:65534

EXPOSE 9105

# Assumes the default --listen port; deployments that change it should override the healthcheck.
HEALTHCHECK --interval=30s --timeout=5s --retries=3 \
    CMD wget -qO- http://localhost:9105/health || exit 1

ENTRYPOINT ["/usr/local/bin/modbus-exporter"]
