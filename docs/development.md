# Development

## Toolchain

Use Go 1.27.5 (the version in `go.mod`), Python 3.11+, Make, and a C compiler.
`GOTOOLCHAIN=local` in the Makefile prevents implicit Go toolchain downloads.
CI targets Linux; local validation also runs on macOS arm64.

The optional React dashboard uses Node 24 LTS with a committed npm lockfile:

```sh
make dashboard-setup dashboard-build build
cd dashboard && PLAYWRIGHT_BROWSERS_PATH=../.cache/playwright npx --no-install playwright install chromium
```

From the repository root, `make dashboard-test` runs Chromium against the real local
Go server. Linux browser setup may need Playwright's `install --with-deps chromium`.
`make check` keeps Go/Python checks independent of Node; the separate dashboard CI
job checks formatting, types, production build, npm audit and browser workflows.
See [launch instructions and credentials](../observability/README.md).

Install Go using https://go.dev/doc/install. An optional `.tools/go` installation
is automatically selected by Make. Override `GO` and `GOFMT` together to use a
different installation. Caches are scoped to this repository.

```sh
make setup-python
make check
make run
make demo
```

Set `PYTHON_BOOTSTRAP=/path/to/python` for virtual-environment creation, or
`PYTHON=/path/to/venv/bin/python` when using an existing environment. Do not install
development dependencies into a system interpreter. Initial setup and vulnerability
scans need network access; normal checks work offline once dependencies are installed.

If a local Python installation lacks system CA trust, configure its trusted CA
bundle (for this macOS environment, `PIP_CERT=/etc/ssl/cert.pem` worked). Do not
disable TLS verification. There is no need to modify system Python for this project.

## Configuration contract

Phase 3 adds `AIOS_SCHEDULING_POLICY` (`fcfs`, `rr`, `priority`, `token`; empty defaults
to FCFS) and `AIOS_SIMULATED_TOKEN_CAPACITY` (nonnegative int64, default 100).
The latter bounds concurrent estimated demand in token mode, independently of
future per-agent billing. Ready plus active runs are bounded by QueueCapacity +
Workers: active runs reserve continuation slots, so ready count can temporarily
exceed the external admission threshold. See [details](learning/phase-3.md).

Precedence is environment over defaults. Only the variables below are read.
Explicit empty values are invalid; missing variables keep defaults. Unknown
environment variables are ignored. No credentials belong in this configuration.

| Variable | Default | Validation / intended meaning |
|---|---|---|
| `AIOS_WORKERS` | `4` | Positive integer; fixed worker count |
| `AIOS_QUEUE_CAPACITY` | `64` | Positive integer; ready-queue bound, excluding active work |
| `AIOS_STEP_TIMEOUT` | `30s` | Positive Go duration; cooperative deadline per step |
| `AIOS_SHUTDOWN_TIMEOUT` | `10s` | Positive Go duration; CLI graceful-drain limit |
| `AIOS_TOKEN_BUDGET` | `10000` | Nonnegative int64; default future per-run total token allowance |
| `AIOS_LOG_LEVEL` | `info` | Exactly `debug`, `info`, `warn`, or `error`; reserved for logging integration |
| `AIOS_MAX_RUNS` | `1024` | Positive integer; all retained run records, including terminal attempts |
| `AIOS_HISTORY_LIMIT` | `256` | Positive integer; retained events per run and maximum history page size |

Zero token budget deliberately means no inference allowance, never unlimited.
Queue capacity may be smaller than worker count. Worker, queue, run-record, and
history bounds are now enforced. Deadlines signal cooperative steps; they cannot
kill arbitrary Go code. Token and financial fields are metadata until inference
admission exists. Positive values are not a guarantee that the host can support
the requested capacity. Financial limits,
provider settings, and scheduler selection will be introduced with their consumers.

```sh
AIOS_WORKERS=2 AIOS_STEP_TIMEOUT=500ms ./bin/aiosd --check-config
```

The output contains the ten documented settings. Durations are strings.
Malformed configuration prints diagnostics to stderr and exits 2 without success
output. `--version` and help are usable even when environment configuration is invalid.
There are no config files or command-line configuration overrides yet.

## Mock execution

```sh
AIOS_WORKERS=2 AIOS_QUEUE_CAPACITY=1 ./bin/aiosd --demo-mock --agents 12 --steps 3 --step-delay 10ms
```

`--demo-mock` is mutually exclusive with `--version` and `--check-config`.
`--agents`, `--steps`, and `--step-delay` require demo mode. The demo handles queue
backpressure by waiting for accepted runs before retrying admission. It uses no
external resources. Results are JSON from actual execution, with no performance
claims. A step timeout, failed run, or cancelled demo exits 1; invalid inputs exit 2.

The mock's delay uses a cancellable timer, not an inference simulation with made-up
usage. CLI interrupt/termination starts shutdown with a fresh grace-period context.
The library accepts a caller-supplied shutdown context. All state is process-local.
Lifecycle controls are exposed through `internal/runtime`, documented in the
[core runtime guide](architecture/core-runtime.md), and exercised in tests.

## Checks

`make check` runs formatting checks, `go vet`, Ruff, `go test -race`, pytest, and
builds `bin/aiosd`. No tests are skipped when a dependency is missing: the command
fails and the environment must be repaired. Use `make fmt` to apply formatting.

`make package-python` builds an sdist and wheel. CI installs the wheel in a fresh
virtual environment, runs the installed package tests, and checks its console script.
The tests validate configuration failures, accepted overrides, exit behavior,
packaging metadata, and unimplemented-command rejection. Go tests additionally
cover the full transition matrix, immutable snapshots, bounded history, stale
results, restarts, queue pressure, pause/wake, cancellation races, executor panics,
timeouts, concurrent controls, and graceful/expired shutdown. Channel barriers
coordinate concurrency assertions; deadlines are watchdogs or explicit timeout tests.

`make audit` runs a pinned govulncheck and pip-audit. Vulnerability databases and
transitive development dependencies can change; audit outcomes are time-dependent.
Findings are not suppressed. There are still no third-party Go or Python runtime dependencies.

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
