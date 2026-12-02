FROM golang:1.26-bookworm AS builder

WORKDIR /app

# Cache Go modules separately from source changes.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=1 go build -ldflags="-w -s" -o main ./cmd/app/main.go && \
    CGO_ENABLED=0 go build -ldflags="-w -s" -o migrate ./cmd/migrate && \
    CGO_ENABLED=0 go build -ldflags="-w -s" -o seed ./cmd/seed

FROM debian:bookworm-slim

WORKDIR /app

RUN apt-get update && apt-get install -y --no-install-recommends \
  ca-certificates \
  libgomp1 \
  && rm -rf /var/lib/apt/lists/* \
  && apt-get clean

RUN addgroup --system appuser && adduser --system --ingroup appuser appuser

COPY --from=builder /app/main /app/migrate /app/seed ./
COPY --from=builder /app/migrations ./migrations

ENV LD_LIBRARY_PATH=/app/lib/face-verification/onnxruntime

RUN mkdir -p /app/logs && chown -R appuser:appuser /app

EXPOSE 8080

USER appuser

CMD ["./main"]
