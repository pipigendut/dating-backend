.PHONY: dev prod build lint test test-integration docs db-up db-down

db-up:
	docker compose -f .docker/docker-compose.db.yml up -d --wait

db-down:
	docker compose -f .docker/docker-compose.db.yml down

lint:
	golangci-lint run ./...

test:
	go test -race ./...

# Unit tests plus the database integration tests, against the local dev
# Postgres (make db-up). Uses a separate database, dating_test, which is wiped
# and rebuilt from the migrations on every run.
TEST_DATABASE_URL ?= postgres://postgres:password@localhost:5432/dating_test?sslmode=disable
test-integration:
	docker exec swipee_db psql -U postgres -tAc "SELECT 1 FROM pg_database WHERE datname='dating_test'" | grep -q 1 \
		|| docker exec swipee_db psql -U postgres -c "CREATE DATABASE dating_test"
	TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -race ./...

# Regenerate the Swagger docs in docs/ from the handler annotations.
docs:
	go run github.com/swaggo/swag/cmd/swag@v1.16.6 init -g cmd/app/main.go -o docs

dev:
	APP_ENV=development go run cmd/app/main.go

prod:
	APP_ENV=production go run cmd/app/main.go

build:
	go build -o bin/app cmd/app/main.go
