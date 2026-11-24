.PHONY: dev prod build lint test db-up db-down

db-up:
	docker compose -f .docker/docker-compose.db.yml up -d --wait

db-down:
	docker compose -f .docker/docker-compose.db.yml down

lint:
	golangci-lint run ./...

test:
	go test -race ./...

dev:
	APP_ENV=development go run cmd/app/main.go

prod:
	APP_ENV=production go run cmd/app/main.go

build:
	go build -o bin/app cmd/app/main.go
