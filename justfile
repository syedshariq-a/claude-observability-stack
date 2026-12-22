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

# Regenerate the files built from Go code: the alert rule tests and the dashboards.
generate:
    go run ./tools/genrules
    go run ./tools/gendashboards

# Fail if a generated file is out of date with the code it comes from.
check-generated: generate
    @git diff --exit-code --stat -- deploy/rules/tests deploy/dashboards
    @test -z "$(git ls-files --others --exclude-standard -- deploy/rules/tests deploy/dashboards)" || { echo "untracked generated files:"; git ls-files --others --exclude-standard -- deploy/rules/tests deploy/dashboards; exit 1; }

# Check the recording and alert rules, and run their unit tests with promtool.
test-rules:
    {{ compose }} build prometheus
    {{ compose }} run --rm --no-deps --entrypoint promtool prometheus check rules /etc/prometheus/rules/plan-budget.yml
    {{ compose }} run --rm --no-deps --entrypoint promtool prometheus test rules /etc/prometheus/rules/tests/plan-budget.test.yml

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
    go test -tags e2e -count=1 -timeout 15m {{ args }} ./e2e/...

# Measure how long `cos statusline` takes, with the collector up and down.
bench-statusline n="200": build
    go run ./tools/benchstatusline -bin bin/cos -n {{ n }}

# Replay the recorded sessions into the running stack.
demo:
    go run ./cmd/cos demo
