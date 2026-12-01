.PHONY: all clean build-api build-agent build-worker build-seeder build-dimensions build-cli build-init test

# Default target - build all binaries
all: build-api build-agent build-worker build-seeder build-dimensions build-cli build-init

# Create bin directory if it doesn't exist
bin:
	@mkdir -p bin

# Build API server
build-api: bin
	@echo "Building API server..."
	@go build -o bin/api ./cmd/api

# Build agent
build-agent: bin
	@echo "Building agent..."
	@go build -o bin/agent ./cmd/agent

# Build worker
build-worker: bin
	@echo "Building worker..."
	@go build -o bin/worker ./cmd/worker

# Build seeder
build-seeder: bin
	@echo "Building seeder..."
	@go build -o bin/seeder ./cmd/seeder

# Build dimensions
build-dimensions: bin
	@echo "Building dimensions..."
	@go build -o bin/dimensions ./cmd/dimensions

# Build CLI
build-cli: bin
	@echo "Building CLI..."
	@go build -o bin/launchbay-cli ./cmd/cli

# Build init
build-init: bin
	@echo "Building init..."
	@go build -o bin/init ./cmd/init

# Clean build artifacts
clean:
	@echo "Cleaning build artifacts..."
	@rm -rf bin

# Run all tests
test:
	@echo "Running all tests..."
	@go test ./...

ent:
	@echo "generating ent"
	@go run -mod=mod entgo.io/ent/cmd/ent generate --feature sql/modifier ./ent/schema