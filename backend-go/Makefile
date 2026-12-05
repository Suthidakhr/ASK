.PHONY: run test lint fixtures

run:
	@set -a; if [ -f .env ]; then . ./.env || exit 1; fi; set +a; go run ./cmd/ask

test:
	go test -race ./...

lint:
	golangci-lint run

# Re-records testdata/contract/ from the unmodified v1 app (needs python3.13 and PyPI access). Not run in CI.
fixtures:
	./scripts/record_v1_fixtures.sh
