# The incentru image. goreleaser supplies the binary for each platform under $TARGETPLATFORM; a plain
# `docker build` builds it from source instead.
#
# Without a command it is a server the incentru app connects to: the pairing code is in the
# container's log. deploy/compose/compose.yaml sets it up with a folder of your own.
#
#   docker run -d --name incentru --restart unless-stopped -p 7438:7438 \
#     -v incentru:/var/lib/incentru <image>
#
# With a setup key it is a node of InCentru Cloud, and needs no port:
#
#   docker run -d --restart unless-stopped -v incentru:/var/lib/incentru \
#     -e INCENTRU_SETUP_KEY='<setup key>' <image> up
FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG TARGETOS TARGETARCH
ARG VERSION=0.0.0-dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN if [ -f "linux/${TARGETARCH}/incentru" ]; then \
      cp "linux/${TARGETARCH}/incentru" /incentru; \
    else \
      CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X github.com/InCentru/incentru/internal/version.Version=${VERSION}" \
        -o /incentru ./cmd/incentru; \
    fi
RUN mkdir -p /state

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /incentru /usr/local/bin/incentru
COPY --from=build --chown=nonroot:nonroot --chmod=0700 /state /var/lib/incentru
ENV INCENTRU_STATE_DIR=/var/lib/incentru INCENTRU_CONTAINER=1 INCENTRU_PAIR_CODE=first-start
VOLUME /var/lib/incentru
EXPOSE 7438
HEALTHCHECK --interval=30s --timeout=5s --start-period=60s --start-interval=3s CMD ["/usr/local/bin/incentru", "health"]
ENTRYPOINT ["/usr/local/bin/incentru"]
CMD ["server", "run"]
