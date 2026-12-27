GO ?= $(if $(wildcard .tools/go/bin/go),$(CURDIR)/.tools/go/bin/go,go)
GOFMT ?= $(if $(wildcard .tools/go/bin/gofmt),$(CURDIR)/.tools/go/bin/gofmt,gofmt)
PYTHON_BOOTSTRAP ?= python3
PYTHON ?= $(CURDIR)/.venv/bin/python
export GOCACHE := $(CURDIR)/.cache/go-build
export GOPATH := $(CURDIR)/.cache/gopath
export GOTOOLCHAIN := local
GOVULNCHECK_VERSION := v1.11.0

.PHONY: help setup-python build run demo check test test-go test-python lint lint-go lint-python fmt package-python audit audit-go audit-python

help:
	@printf '%s\n' 'make setup-python  Create .venv and install development tools and SDK' 'make build         Build the Go executable into bin/aiosd' 'make run           Validate default/environment configuration' 'make demo          Run six mock agents through three steps' 'make check         Lint, test, and build (no paid APIs)' 'make fmt           Apply Go and Python formatting' 'make package-python Build the Python sdist and wheel' 'make audit         Check known vulnerabilities (network required)'

setup-python:
	$(PYTHON_BOOTSTRAP) -m venv .venv
	$(PYTHON) -m pip install -r sdk/python/requirements-dev.txt
	$(PYTHON) -m pip install --no-build-isolation -e sdk/python

build:
	$(GO) build -trimpath -o bin/aiosd ./cmd/aiosd
	$(GO) build -trimpath -o bin/aiosbench ./cmd/aiosbench
	$(GO) build -trimpath -o bin/aioseval ./cmd/aioseval
	$(GO) build -trimpath -o bin/aiosinfer ./cmd/aiosinfer
	$(GO) build -trimpath -o bin/aiosrpc ./cmd/aiosrpc
	$(GO) build -trimpath -o bin/aiostools ./cmd/aiostools
	$(GO) build -trimpath -o bin/aiosrecover ./cmd/aiosrecover
	$(GO) build -trimpath -o bin/aioscollab ./cmd/aioscollab
	$(GO) build -trimpath -o bin/aiosweb ./cmd/aiosweb
	$(GO) build -trimpath -o bin/aioshealth ./cmd/aioshealth

.PHONY: dashboard-setup dashboard-build dashboard-test
dashboard-setup:
	cd dashboard && npm ci --ignore-scripts --cache ../.cache/npm

dashboard-build:
	cd dashboard && npm run lint && npm run build

dashboard-test:
	cd dashboard && PLAYWRIGHT_BROWSERS_PATH=../.cache/playwright npm test

.PHONY: test-tools-integration demo-tools
test-tools-integration:
	AIOS_TEST_MCP_HTTP=1 AIOS_TEST_TELEMETRY_HTTP=1 $(GO) test -race -count=1 ./internal/tools ./internal/runtime ./internal/telemetry

demo-tools:
	$(GO) run ./cmd/aiostools --approve

.PHONY: generate test-integration
.PHONY: test-postgres
test-postgres:
	@test -n "$$AIOS_TEST_POSTGRES_DSN" || { echo 'Set AIOS_TEST_POSTGRES_DSN to a test database'; exit 1; }
	$(GO) test -race -count=1 ./internal/memory ./internal/recovery ./internal/runtime ./internal/workflowdemo ./internal/evaluation

generate:
	GOBIN=$(CURDIR)/.tools/bin $(GO) install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
	GOBIN=$(CURDIR)/.tools/bin $(GO) install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
	mkdir -p internal/rpc/pb
	$(PYTHON) -m grpc_tools.protoc -I proto --plugin=protoc-gen-go=$(CURDIR)/.tools/bin/protoc-gen-go --plugin=protoc-gen-go-grpc=$(CURDIR)/.tools/bin/protoc-gen-go-grpc --go_out=. --go_opt=module=github.com/MeemMMorshed/AIOS --go-grpc_out=. --go-grpc_opt=module=github.com/MeemMMorshed/AIOS --python_out=sdk/python/src --pyi_out=sdk/python/src --grpc_python_out=sdk/python/src proto/aios_sdk/runtime.proto

test-integration: build
	AIOS_RPC_BINARY=$(CURDIR)/bin/aiosrpc AIOS_RECOVERY_BINARY=$(CURDIR)/bin/aiosrecover AIOS_COLLAB_BINARY=$(CURDIR)/bin/aioscollab $(PYTHON) -m pytest -q tests/integration

.PHONY: bench
bench:
	$(GO) test ./internal/scheduler -run '^$$' -bench . -benchmem

.PHONY: evaluate
evaluate:
	$(GO) run ./cmd/aioseval --matrix --repeats 3

run:
	$(GO) run ./cmd/aiosd --check-config

demo:
	$(GO) run ./cmd/aiosd --demo-mock

check: lint test build

test: test-go test-python

test-go:
	$(GO) test -race ./...

test-python:
	$(PYTHON) -m pytest -c sdk/python/pyproject.toml sdk/python/tests

lint: lint-go lint-python

lint-go:
	@unformatted="$$($(GOFMT) -l cmd internal benchmarks)" || exit $$?; test -z "$$unformatted" || { printf '%s\n' "$$unformatted"; exit 1; }
	$(GO) vet ./...

lint-python:
	$(PYTHON) -m ruff check sdk/python
	$(PYTHON) -m ruff format --check sdk/python
	$(PYTHON) -m ruff check tests/integration
	$(PYTHON) -m ruff format --check tests/integration
	$(PYTHON) -m ruff check benchmarks/*.py deployments/*.py
	$(PYTHON) -m ruff format --check benchmarks/*.py deployments/*.py

fmt:
	$(GOFMT) -w cmd internal benchmarks
	$(PYTHON) -m ruff format sdk/python

package-python:
	$(PYTHON) -m build --no-isolation --outdir dist/python sdk/python

audit: audit-go audit-python

audit-go:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

audit-python:
	$(PYTHON) -m pip_audit --progress-spinner off -r sdk/python/requirements-dev.txt
