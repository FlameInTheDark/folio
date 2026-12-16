FROM golang:1.27-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/filo ./cmd/filo

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S app && adduser -S -G app app

COPY --from=build /out/filo /usr/local/bin/filo

USER app
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/filo"]
