.PHONY: all test lint fmt fmt-check vet build ci run load clean cyclo cyclo-all cognitive cognitive-high

# Default target - runs lint and tests
all: lint test

# Local checks used by the agent flow before a pull request leaves draft
ci: fmt-check vet lint test build

# Start the compose cluster for local testing
run:
	docker compose up -d --build

# Load test against the compose cluster. Writes docs/perf/001-carga-e-custo.md
load:
	docker compose up -d --build
	LOAD_URL=http://localhost:8083 LOAD_USER=local LOAD_PASS=local go run ./cmd/load

# Run tests without the load scenarios. `go test -v -race ./...` still runs them.
test:
	@echo "Running tests..."
	go test -v -race -short ./...

# Run linter (golangci-lint)
lint:
	@echo "Running linter..."
	GOTOOLCHAIN=go1.26.12 golangci-lint run ./...

# Format code
fmt:
	@echo "Formatting code..."
	go fmt ./...

# Fail when a Go file is not gofmt-clean
fmt-check:
	@echo "Checking gofmt..."
	@fmt_out="$$(gofmt -l .)"; \
	if [ -n "$$fmt_out" ]; then \
		echo "Unformatted files:"; \
		echo "$$fmt_out"; \
		exit 1; \
	fi

# Run go vet
vet:
	@echo "Running go vet..."
	go vet ./...

# Build every package
build:
	@echo "Building..."
	go build ./...

# Run tests with coverage
coverage:
	@echo "Running tests with coverage..."
	go test -v -race -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report generated: coverage.html"

# Clean build artifacts
clean:
	@echo "Cleaning..."
	rm -f coverage.out coverage.html
	go clean

# Install development tools
tools:
	@echo "Installing development tools..."
	go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
	go install github.com/fzipp/gocyclo/cmd/gocyclo@latest
	go install github.com/uudashr/gocognit/cmd/gocognit@latest

# Generate mocks
mocks:
	@echo "Generating mocks..."
	go generate ./...

# Cyclomatic complexity analysis - top 15 offenders (complexity > 10 is considered high)
cyclo:
	@echo "Analyzing cyclomatic complexity (top 15 offenders)..."
	@gocyclo -top 15 -ignore "_test|mocks" .

# Cyclomatic complexity analysis - all functions above threshold
cyclo-all:
	@echo "Functions with cyclomatic complexity > 10:"
	@gocyclo -over 10 -ignore "_test|mocks" . || echo "No functions with complexity > 10 found"

# Cognitive complexity analysis (alternative metric)
cognitive:
	@echo "Analyzing cognitive complexity (top 15 offenders)..."
	@gocognit -top 15 -ignore "_test|mocks" .

# Cognitive complexity - only high complexity (> 15)
cognitive-high:
	@echo "Functions with HIGH cognitive complexity (> 15):"
	@gocognit -over 15 -ignore "_test|mocks" . || echo "No functions with complexity > 15 found"
