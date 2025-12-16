.PHONY: run test integration build seed
run:
	go run ./cmd/server
test:
	go test -race ./...
integration:
	test -n "$$TEST_DATABASE_URL"
	go test -race -count=1 ./internal/api -run TestPostgresAPI -v
build:
	go build -o bin/financex ./cmd/server
seed:
	go run ./cmd/seed -rows 1200000
