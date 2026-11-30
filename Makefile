APP_NAME := ai-insight-advisor
BIN_DIR  := bin

.PHONY: help run http migrate-up migrate-down migrate-status build test vet fmt tidy clean

help:
	@echo "Available targets:"
	@echo "  make run    - Run HTTP server (listener)"
	@echo "  make migrate-up     - Apply pending database migrations"
	@echo "  make migrate-down   - Roll back the latest database migration"
	@echo "  make migrate-status - Show database migration status"
	@echo "  make build  - Build binary to $(BIN_DIR)/$(APP_NAME)"
	@echo "  make test   - Run unit tests with race detector"
	@echo "  make vet    - Run go vet"
	@echo "  make fmt    - Format Go files with gofmt"
	@echo "  make tidy   - Run go mod tidy"
	@echo "  make clean  - Remove build artifacts"

run:
	go run . listener

http: run

migrate-up:
	go run . migrate up

migrate-down:
	go run . migrate down

migrate-status:
	go run . migrate status

build:
	@mkdir -p $(BIN_DIR)
	go build -o $(BIN_DIR)/$(APP_NAME) .

test:
	go test -race -v ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

tidy:
	go mod tidy

clean:
	rm -rf $(BIN_DIR)
