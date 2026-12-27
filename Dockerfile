# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod sh -c 'for i in 1 2 3 4 5; do go mod download && exit 0; sleep 3; done; exit 1'

COPY . .
RUN --mount=type=cache,target=/go/pkg/mod CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/folio ./cmd/folio

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata ffmpeg poppler-utils exiftool \
 && addgroup -S app && adduser -S -G app app

COPY --from=build /out/folio /usr/local/bin/folio

USER app
EXPOSE 8080 8081
ENTRYPOINT ["/usr/local/bin/folio"]
