FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/workorch ./cmd/workorch

FROM alpine:3.21
RUN apk add --no-cache bash ca-certificates git
COPY --from=builder /out/workorch /usr/local/bin/workorch
ENTRYPOINT ["workorch"]
