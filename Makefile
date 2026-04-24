BINARY      := bin/gateway
MODULE      := github.com/vmgriest/rate-limiter
COMPOSE     := docker compose -f deployments/docker-compose.yml

.PHONY: run build test bench tidy lint docker-up docker-down docker-logs load-test clean help

## run: start the gateway locally (requires Redis on localhost:6379)
run:
	go run ./cmd/gateway

## build: compile a statically-linked binary to bin/gateway
build:
	mkdir -p bin
	CGO_ENABLED=0 go build -ldflags="-w -s" -o $(BINARY) ./cmd/gateway

## test: run all tests with race detector
test:
	go test -race -count=1 -timeout 30s ./...

## bench: run benchmarks
bench:
	go test -bench=. -benchmem -benchtime=5s ./...

## tidy: sync go.mod / go.sum
tidy:
	go mod tidy

## lint: run golangci-lint (install: https://golangci-lint.run)
lint:
	golangci-lint run ./...

## docker-up: start the full local stack (gateway + Redis + Prometheus + Grafana)
docker-up:
	$(COMPOSE) up -d --build

## docker-down: stop the local stack
docker-down:
	$(COMPOSE) down

## docker-logs: tail gateway logs
docker-logs:
	$(COMPOSE) logs -f gateway

## load-test: run k6 load test against localhost:8080 (requires k6)
load-test:
	k6 run k6/load-test.js

## clean: remove build artifacts
clean:
	rm -rf bin/

help:
	@grep -E '^## ' Makefile | sed 's/## //'
