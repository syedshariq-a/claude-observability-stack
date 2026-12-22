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

# Check every config file with the tool that ships with each image.
check-config:
    {{ compose }} config -q
    {{ compose }} build
    {{ compose }} run --rm --no-deps --entrypoint promtool prometheus check config /etc/prometheus/prometheus.yml
    {{ compose }} run --rm --no-deps collector validate --config=/etc/otelcol-contrib/config.yaml
    {{ compose }} run --rm --no-deps --entrypoint amtool alertmanager check-config /etc/alertmanager/alertmanager.yml
    {{ compose }} run --rm --no-deps loki -config.file=/etc/loki/local-config.yaml -verify-config

# Start the local stack, building its images first.
stack-up:
    {{ compose }} up -d --build --wait

# Stop the local stack. Data stays in its volumes.
stack-down:
    {{ compose }} down

# Run the end-to-end tests against a running stack (`just stack-up` first).
e2e *args:
    go test -tags e2e -count=1 {{ args }} ./e2e/...

# Measure how long `cos statusline` takes, with the collector up and down.
bench-statusline n="200": build
    go run ./tools/benchstatusline -bin bin/cos -n {{ n }}

# Replay the recorded sessions into the running stack.
demo:
    go run ./cmd/cos demo
