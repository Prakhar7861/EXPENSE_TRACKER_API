FROM golang:alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=linux go build -o /api ./cmd/api

FROM alpine:latest

RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -H appuser

WORKDIR /app
COPY --from=builder /api ./api
USER appuser

EXPOSE 8080
CMD ["./api"]
