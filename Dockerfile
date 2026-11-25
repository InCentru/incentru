# The agent image. goreleaser supplies the binary for each platform under $TARGETPLATFORM; a plain
# `docker build` builds it from source instead.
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
ENV INCENTRU_STATE_DIR=/var/lib/incentru
VOLUME /var/lib/incentru
HEALTHCHECK --interval=30s --timeout=5s CMD ["/usr/local/bin/incentru", "health"]
ENTRYPOINT ["/usr/local/bin/incentru"]
CMD ["up"]
