.DEFAULT_GOAL := run

.PHONY: fmt vet test run db-up
.PHONY: migrate-status migrate-up migrate-down
.PHONY: sql-check sql-gen
.PHONY: test-integration

fmt:
	go fmt ./...

vet: fmt
	go vet ./...

test: vet
	go test ./...

run: vet
	go run ./cmd/api

db-up:
	docker compose up -d --wait db

migrate-status:
	go run ./cmd/migrate status

migrate-up:
	go run ./cmd/migrate up

migrate-down:
	go run ./cmd/migrate down-one

sql-check:
	sqlc compile

sql-gen: sql-check
	sqlc generate

test-integration:
	@test -n "$$TEST_DATABASE_URL" || \
		(echo "TEST_DATABASE_URL is required"; exit 1)
	go test -v -count=1 ./internal/store

# docker compose exec -T db psql -X -v ON_ERROR_STOP=1 -U tessera -d tessera -1 -f - < db/bootstrap.local.sql

# docker compose exec db psql -X -U tessera -d tessera

# docker compose exec db psql -X -h 127.0.0.1 -U tessera_app -d tessera -Atc "SELECT current_user;"