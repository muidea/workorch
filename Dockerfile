FROM golang:1.26-alpine AS builder
WORKDIR /src
ARG VERSION=v0.1.0
ARG COMMIT=none
ARG DATE=unknown
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${DATE}" -o /out/workorch ./cmd/workorch

FROM alpine:3.21
RUN apk add --no-cache bash ca-certificates git
COPY --from=builder /out/workorch /usr/local/bin/workorch
ENTRYPOINT ["workorch"]
