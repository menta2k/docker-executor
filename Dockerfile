# Build the docker-executor daemon.
# Pinned to the build platform so the Go toolchain cross-compiles to the target
# arch instead of running under slow QEMU emulation.
FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build
WORKDIR /src

# Cache dependencies first.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# TARGETOS/TARGETARCH are provided by buildx for each target platform.
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/docker-executor ./cmd/docker-executor

# The scratch image keeps the final image tiny and the attack surface minimal.
FROM scratch
# CA certs are needed for HTTPS notification URLs (Slack, etc.).
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/docker-executor /docker-executor
EXPOSE 8080
ENTRYPOINT ["/docker-executor"]
