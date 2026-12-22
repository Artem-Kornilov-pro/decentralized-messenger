# Decentralized Messenger — common developer tasks.

BINARY      := messenger
BIN_DIR     := bin
PKG         := ./...
DOCKER_IMAGE ?= decentralized-messenger:latest

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) \
		| awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

.PHONY: build
build: ## Build the messenger binary into bin/
	go build -trimpath -o $(BIN_DIR)/$(BINARY) ./cmd/messenger

.PHONY: run
run: ## Run the HTTP node (in-memory adapters)
	go run ./cmd/messenger

.PHONY: demo
demo: ## Run the in-process demonstration
	go run ./cmd/messenger -demo

.PHONY: test
test: ## Run tests with the race detector
	go test -race -count=1 $(PKG)

.PHONY: test-integration
test-integration: ## Run tests against the ScyllaDB, Redis and RabbitMQ of the compose stack
	docker compose up -d --wait scylladb redis rabbitmq
	SCYLLA_TEST_HOSTS=127.0.0.1 REDIS_TEST_ADDR=127.0.0.1:6379 \
	RABBITMQ_TEST_URL=amqp://messenger:messenger@127.0.0.1:5672/ \
		go test -count=1 $(PKG)

.PHONY: vet
vet: ## Run go vet
	go vet $(PKG)

.PHONY: fmt
fmt: ## Format all Go source
	gofmt -w .

.PHONY: fmt-check
fmt-check: ## Fail if any file is not gofmt-formatted
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "Not gofmt-formatted:"; echo "$$unformatted"; exit 1; \
	fi

.PHONY: tidy
tidy: ## Tidy go.mod / go.sum
	go mod tidy

.PHONY: check
check: fmt-check vet build test ## Run the backend checks

.PHONY: docker
docker: ## Build the Docker image
	docker build -f docker/Dockerfile -t $(DOCKER_IMAGE) .

.PHONY: compose-up
compose-up: ## Start the app on :8000 with ScyllaDB, Redis and RabbitMQ
	docker compose up --build

.PHONY: compose-monitoring
compose-monitoring: ## Same, plus Grafana on :3000
	docker compose --profile monitoring up --build

.PHONY: compose-mirror
compose-mirror: ## Same, plus a mirror node on :8001
	docker compose --profile mirror up --build

.PHONY: compose-down
compose-down: ## Stop the stack, keeping its data
	docker compose --profile monitoring --profile mirror down

.PHONY: compose-clean
compose-clean: ## Stop the stack and delete its data
	docker compose --profile monitoring --profile mirror down -v

.PHONY: web-dev
web-dev: ## Run the frontend dev server on :5173 against a node on :8080
	cd web && npm install && npm run dev

.PHONY: web-check
web-check: ## Lint, test and build the frontend
	cd web && npm ci && npm run lint && npm test && npm run build

.PHONY: test-e2e
test-e2e: ## Run the browser tests against an in-memory node
	cd web && npm ci && npx playwright install chromium && npm run test:e2e

.PHONY: audit
audit: ## Check dependencies for known vulnerabilities
	go run golang.org/x/vuln/cmd/govulncheck@latest $(PKG)
	cd web && npm audit

.PHONY: clean
clean: ## Remove build artifacts
	rm -rf $(BIN_DIR)
