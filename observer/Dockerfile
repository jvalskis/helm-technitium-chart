# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src/observer
COPY observer/go.mod observer/go.sum ./
RUN go mod download
COPY observer/ ./
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
    -trimpath -ldflags="-s -w -X main.version=$VERSION" \
    -o /out/primary-observer ./cmd/primary-observer
# Retain the Go and dependency redistribution notices with the binary.
RUN mkdir -p /licenses/go && cp /usr/local/go/LICENSE /licenses/go/LICENSE && \
    go list -m -f '{{if .Dir}}{{.Path}} {{.Dir}}{{end}}' all | \
    while read -r module directory; do \
      [ "$directory" = /src/observer ] && continue; \
      mkdir -p "/licenses/$module"; \
      find "$directory" -maxdepth 1 -type f \
        \( -iname 'license*' -o -iname 'notice*' -o -iname 'copying*' \) \
        -exec cp '{}' "/licenses/$module/" \;; \
    done

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
LABEL org.opencontainers.image.source="https://github.com/jvalskis/helm-technitium-chart" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.title="Technitium primary observer"
COPY --from=build /out/primary-observer /primary-observer
COPY --from=build /licenses /licenses
COPY LICENSE /licenses/helm-technitium-chart/LICENSE
USER 1000:1000
ENTRYPOINT ["/primary-observer"]
