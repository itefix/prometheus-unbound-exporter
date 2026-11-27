FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod *.go ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /unbound-exporter .

FROM scratch
COPY --from=build /unbound-exporter /unbound-exporter
USER 65532:65532
EXPOSE 9167
# Unhealthy when either the HTTP server or the connection to Unbound is down
HEALTHCHECK --interval=30s --timeout=15s --start-period=5s \
    CMD ["/unbound-exporter", "healthcheck"]
ENTRYPOINT ["/unbound-exporter"]
CMD ["serve"]
