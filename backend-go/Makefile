.PHONY: run test test-integration lint generate migrate migrate-status fixtures

# Loads .env (if present) as shell, exporting every variable. `set -e` makes any
# line that fails (a syntax error, or an unquoted value the shell runs as a
# command) stop the recipe before Go starts, wherever the line is (DW-24).
LOAD_ENV = set -a; if [ -f .env ]; then set -e; . ./.env; set +e; fi; set +a

# The test database from docker-compose.yml (`docker compose up -d db`); override to use another.
TEST_DATABASE_URL ?= postgres://ask:ask@localhost:55432/ask_test?sslmode=disable

run:
	@$(LOAD_ENV); go run ./cmd/ask

test:
	go test -race ./...

# Unit + integration tests against a real PostgreSQL, one package at a time (D-099).
# -count=1: test results are cached by Go, but the database state is not part of the cache key.
test-integration:
	TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -race -count=1 -tags integration -p 1 ./...

lint:
	golangci-lint run

# Regenerates internal/store/sqlc/ from internal/store/queries/*.sql (sqlc v1.31.1). Commit the result.
generate:
	sqlc generate

migrate:
	@$(LOAD_ENV); go run ./cmd/ask migrate up

migrate-status:
	@$(LOAD_ENV); go run ./cmd/ask migrate status

# Re-records testdata/contract/ from the unmodified v1 app (needs python3.13 and PyPI access). Not run in CI.
fixtures:
	./scripts/record_v1_fixtures.sh
