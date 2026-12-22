set shell := ["bash", "-euo", "pipefail", "-c"]

compose := "docker compose -f deploy/compose/compose.yaml"

# List the recipes.
default:
    @just --list --unsorted

# Download Go modules and install the git hooks.
setup:
    go mod download
    pre-commit install

# Check formatting, vet and lint.
lint:
    golangci-lint fmt --diff
    go vet ./...
    golangci-lint run

# Fix what can be fixed automatically.
fmt:
    golangci-lint fmt

# Run the unit tests with the race detector. Extra arguments go to `go test`.
test *args:
    go test -race {{ args }} ./...

# Look for known vulnerabilities in the code and the Go release.
vuln:
    govulncheck ./...

# Build the binary into bin/.
build:
    go build -trimpath -o bin/cos ./cmd/cos

# Start the local stack.
stack-up:
    {{ compose }} up -d --wait

# Stop the local stack. Data stays in its volumes.
stack-down:
    {{ compose }} down
