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
	$(GO) build -trimpath -o bin/aiosinfer ./cmd/aiosinfer

.PHONY: bench
bench:
	$(GO) test ./internal/scheduler -run '^$$' -bench . -benchmem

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
	@unformatted="$$($(GOFMT) -l cmd internal)" || exit $$?; test -z "$$unformatted" || { printf '%s\n' "$$unformatted"; exit 1; }
	$(GO) vet ./...

lint-python:
	$(PYTHON) -m ruff check sdk/python
	$(PYTHON) -m ruff format --check sdk/python

fmt:
	$(GOFMT) -w cmd internal
	$(PYTHON) -m ruff format sdk/python

package-python:
	$(PYTHON) -m build --no-isolation --outdir dist/python sdk/python

audit: audit-go audit-python

audit-go:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

audit-python:
	$(PYTHON) -m pip_audit --progress-spinner off -r sdk/python/requirements-dev.txt
