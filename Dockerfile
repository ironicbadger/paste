# CI supplies a named build context with the same layout as this stage.
FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY src/ ./src/
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/$TARGETARCH/paste ./src \
    && mkdir -p /out/data/tailscale

FROM scratch
ARG TARGETARCH
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build --chown=65532:65532 /out/data /data
COPY --from=build /out/$TARGETARCH/paste /paste
COPY licenses /licenses
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/paste"]
