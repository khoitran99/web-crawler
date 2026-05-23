.PHONY: build test test-int lint run migrate sqlc deps up down

# ── Dependencies ────────────────────────────────────────────────────────────
deps:
	go mod tidy

# ── Build ────────────────────────────────────────────────────────────────────
build:
	go build ./cmd/...

# ── Tests ────────────────────────────────────────────────────────────────────
test:
	go test ./internal/... -v -race -count=1

test-int:
	go test ./tests/integration/... -v -race -count=1 -timeout 120s

# ── Lint ─────────────────────────────────────────────────────────────────────
lint:
	golangci-lint run ./...

# ── Run ──────────────────────────────────────────────────────────────────────
run:
	go run cmd/crawler/main.go --seeds seeds.txt --workers 10

# ── Database ─────────────────────────────────────────────────────────────────
migrate:
	go run cmd/migrate/main.go up

migrate-down:
	go run cmd/migrate/main.go down

# ── sqlc codegen ─────────────────────────────────────────────────────────────
sqlc:
	sqlc generate

# ── Docker ───────────────────────────────────────────────────────────────────
up:
	docker-compose up -d

down:
	docker-compose down
