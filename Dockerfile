# Multi-stage Dockerfile for wejscia-server
FROM golang:1.23-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/wejscia-server ./cmd/server

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata
ENV TZ=Europe/Warsaw

WORKDIR /app
COPY --from=builder /out/wejscia-server /app/wejscia-server

EXPOSE 8080
ENTRYPOINT ["/app/wejscia-server"]
