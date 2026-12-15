# Development

## Toolchain

Use Go 1.27.5 (the version in `go.mod`), Python 3.11+, Make, and a C compiler.
`GOTOOLCHAIN=local` in the Makefile prevents implicit Go toolchain downloads.
CI targets Linux; local Phase 1 validation also runs on macOS arm64.

Install Go using https://go.dev/doc/install. An optional `.tools/go` installation
is automatically selected by Make. Override `GO` and `GOFMT` together to use a
different installation. Caches are scoped to this repository.

```sh
make setup-python
make check
make run
```

Set `PYTHON_BOOTSTRAP=/path/to/python` for virtual-environment creation, or
`PYTHON=/path/to/venv/bin/python` when using an existing environment. Do not install
development dependencies into a system interpreter. Initial setup and vulnerability
scans need network access; normal checks work offline once dependencies are installed.

If a local Python installation lacks system CA trust, configure its trusted CA
bundle (for this macOS environment, `PIP_CERT=/etc/ssl/cert.pem` worked). Do not
disable TLS verification. There is no need to modify system Python for this project.

## Configuration contract

Precedence is environment over defaults. Only the variables below are read.
Explicit empty values are invalid; missing variables keep defaults. Unknown
environment variables are ignored. No credentials belong in this configuration.

| Variable | Default | Validation / intended meaning |
|---|---|---|
| `AIOS_WORKERS` | `4` | Positive integer; future agent-step concurrency |
| `AIOS_QUEUE_CAPACITY` | `64` | Positive integer; future ready-queue bound, excluding active work |
| `AIOS_STEP_TIMEOUT` | `30s` | Positive Go duration; future step deadline |
| `AIOS_SHUTDOWN_TIMEOUT` | `10s` | Positive Go duration; future graceful-drain limit |
| `AIOS_TOKEN_BUDGET` | `10000` | Nonnegative int64; default future per-run total token allowance |
| `AIOS_LOG_LEVEL` | `info` | Exactly `debug`, `info`, `warn`, or `error` |

Zero token budget deliberately means no inference allowance, never unlimited.
Queue capacity may be smaller than worker count. These values are **validated but
not enforced** in Phase 1 because execution does not exist yet. Positive values are
not a guarantee that the host can support the requested capacity. Financial limits,
provider settings, and scheduler selection will be introduced with their consumers.

```sh
AIOS_WORKERS=2 AIOS_STEP_TIMEOUT=500ms ./bin/aiosd --check-config
```

The output contains only the six documented settings. Durations are strings.
Malformed configuration prints diagnostics to stderr and exits 2 without success
output. `--version` and help are usable even when environment configuration is invalid.
There are no config files or command-line configuration overrides yet.

## Checks

`make check` runs formatting checks, `go vet`, Ruff, `go test -race`, pytest, and
builds `bin/aiosd`. No tests are skipped when a dependency is missing: the command
fails and the environment must be repaired. Use `make fmt` to apply formatting.

`make package-python` builds an sdist and wheel. CI installs the wheel in a fresh
virtual environment, runs the installed package tests, and checks its console script.
The tests validate configuration failures, accepted overrides, exit behavior,
packaging metadata, and unimplemented-command rejection.

`make audit` runs a pinned govulncheck and pip-audit. Vulnerability databases and
transitive development dependencies can change; audit outcomes are time-dependent.
Findings are not suppressed. Phase 1 has no third-party Go or Python runtime dependencies.

GitHub Actions permissions are read-only and no workflow publishes a package or
image. Docker images wait until there is a service worth deploying. Normal tests
will remain independent of real model providers; future integration tests must opt in.

## Updating tools

Verify official release documentation; update `go.mod`, Python direct pins, build
backend, Makefile audit-tool version, or workflow action SHA as appropriate. Run
checks, wheel installation, and audits before recording the change in implementation
status. A full transitive lock is deferred until the SDK has runtime dependencies.

References: [Go flags](https://pkg.go.dev/flag),
[Python packaging](https://packaging.python.org/en/latest/tutorials/packaging-projects/),
[pytest integration](https://docs.pytest.org/en/stable/explanation/goodpractices.html),
[Ruff configuration](https://docs.astral.sh/ruff/configuration/),
[Go vulnerability tooling](https://go.dev/doc/security/vuln/).
