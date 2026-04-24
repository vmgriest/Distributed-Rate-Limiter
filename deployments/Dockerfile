# ── build stage ────────────────────────────────────────────────────────────────
FROM golang:1.22-alpine AS builder

WORKDIR /app

# Cache dependency downloads as a separate layer.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-w -s" \
    -o gateway \
    ./cmd/gateway

# ── runtime stage ──────────────────────────────────────────────────────────────
# distroless/static has no shell – smallest possible attack surface.
FROM gcr.io/distroless/static-debian12

COPY --from=builder /app/gateway /gateway

EXPOSE 8080

ENTRYPOINT ["/gateway"]
