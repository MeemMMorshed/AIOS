# Implementation status

Updated: 2026-12-15 (America/Toronto).

## Phase 2 delivery

The user explicitly approved Phase 2 on 2026-12-15. The in-memory core runtime is
implemented. Phase 3 is proposed in the roadmap and remains unapproved.

| Item | State | Evidence |
|---|---|---|
| Agent Control Blocks | Implemented | Unique agent/run IDs, attempts, metadata, timestamps, generations, failure details |
| Lifecycle / Process Manager | Implemented | Eight-state transition table; register/start/pause/resume/cancel/status/list/history |
| Safe restart | Implemented for trusted replay-safe failures | New run ID, prior attempt retained, duplicate successors rejected |
| Mock execution | Implemented | Fixed Go worker pool, removable bounded queue, cooperative step contract |
| Backpressure | Implemented | Failed admission preserves state; queued cancellation immediately releases capacity |
| Waiting and wake | Implemented for explicit local events | Waiting releases workers; pending pause acknowledged when event settles |
| Cancellation and shutdown | Implemented cooperatively | Current-step grace period, deadline signalling, actual-exit Done channel |
| History / snapshots | Implemented in memory | Bounded events, sequence pagination/eviction metadata, copied mutable fields |
| Retention limits | Implemented | Configurable max run records and per-run event retention |
| Demo and CI | Implemented | `--demo-mock`, `make demo`, CI smoke workload |
| Learning and scope docs | Updated | Core runtime guide, Phase 2 concurrency notes, roadmap |

### Phase 2 validation

Local platform: macOS arm64, Go 1.27.5, Python 3.11.5.

| Check | Result |
|---|---|
| `make check` | Passed: formatting, Go vet, Ruff, all Go race tests, 3 Python tests, build |
| Lifecycle tests | Full transition matrix, invalid controls, cancel/complete races, stale results, copies, history, restart |
| Worker tests | Capacity, queue pressure, pause/resume/wake, duplicate Start, concurrent reads/controls, errors/panics/timeouts |
| Shutdown tests | Graceful completion, no further steps, admission rejection, deadline cancellation, uncooperative-step honesty |
| CLI smoke workload | 12 mock agents, 2 workers, queue capacity 1; all completed 3 steps with 8 history events each |
| Existing CLI | Version and default/overridden configuration verified |
| Documentation / CI definition | Relative links and fences checked across 28 Markdown files; workflow YAML parsed |
| Hosted CI | Workflow updated; remote execution not verified in this session |

The smoke workload is a correctness check, not a benchmark or performance result.
No dependencies were added. Phase 1's vulnerability/package checks below are historical;
fresh vulnerability scans and Python packaging were not needed for the unchanged
dependency and SDK files. Go tests and the existing Python tests were run locally.

## Phase 1 baseline (completed 2026-12-14)

Phase 1 established the repository foundation. This table records its original scope;
the Phase 2 table above describes the current implementation.

| Item | State | Evidence |
|---|---|---|
| Workspace/research review | Complete | Empty initial Git workspace; original paper and repository credited in README |
| MVP scope and roadmap | Complete | `docs/roadmap.md` and architecture documents |
| Component ownership/contracts | Documented design | `docs/architecture/`; contracts are not executable managers |
| Architecture diagrams | Complete | Seven architecture diagrams, plus README overview |
| Decision records | Complete | Eleven ADRs in `docs/adr/` |
| Go module/bootstrap | Implemented | `go.mod`, `cmd/aiosd`; help/version/config only |
| Configuration validation | Implemented | `internal/config`; defaults, typed parsing, validation and errors |
| Python package foundation | Implemented | Installed metadata, module/console entry points, typing marker |
| Development tooling | Implemented | Makefile, EditorConfig, Git ignore, pinned direct Python tools |
| CI definition | Implemented; remote run pending | Go checks, Python 3.11/3.14 matrix, wheel install, advisory scans |
| Benchmark methodology | Documented design | No benchmark implementation or results yet |

### Phase 1 validation record

Local platform: macOS arm64; Go 1.27.5; Python 3.11.5. The Go archive was downloaded
from go.dev and checked against the official SHA-256 before local extraction.
The toolchain lives in ignored `.tools/go`; Python tools live in ignored `.venv`.
No system Go installation was changed.

| Check | Result |
|---|---|
| `make check` | Passed: Go formatting/vet, Ruff lint/format, Go race tests, pytest, Go build |
| Go tests | Passed for `cmd/aiosd` and `internal/config` |
| Python tests | 3 passed on Python 3.11.5 |
| `make package-python` | Passed: sdist and wheel built; wheel built from sdist |
| Fresh wheel environment | Passed: 3 tests against the installed wheel and console entry-point smoke check |
| Bootstrap smoke checks | Version, default JSON, and environment overrides passed |
| `make audit` | govulncheck and pip-audit reported no known vulnerabilities |
| Workflow definition | YAML parsed; expected three jobs present; remote execution not performed |
| Documentation links | Relative links and code-fence balance checked across 26 Markdown files |

Audits cover Go reachable code/standard library and the resolved Python development
requirements at check time. There are no third-party runtime dependencies yet.
Advisory results can change. Python direct tools and build backend are pinned;
transitive development dependencies are resolver-managed, not fully locked.

The first network metadata request was blocked by sandbox DNS; the authorized
download succeeded with network access. The local Python system CA configuration
also failed HTTPS verification during metadata lookup. System curl and an explicit
trusted system CA bundle resolved it without disabling TLS verification. No code
test failures have been suppressed.

## Not implemented

Replaceable scheduler policies, fairness guarantees, inference budget enforcement,
providers, RPCs, Python runtime client methods, tools, authorization, context/memory
managers, PostgreSQL, checkpoints, messages, model evaluations, telemetry exporters,
dashboard, containers, and deployment are future work. Current queue/worker stats
are local snapshots, not Prometheus/OpenTelemetry integration.

No benchmark results, throughput claims, security guarantees, or crash-recovery
claims are made. Budget, permissions, priority, and memory/checkpoint references
are metadata. All state is lost on process exit. A Go step that ignores cancellation
can outlive a shutdown call; Phase 2 does not sandbox arbitrary code. Terminal records
remain until process exit and count against the configured run-record limit.
No package has been published and the agent made no commits or pushes during Phase 2.
No project code license has been selected.

## Next gate

Review and approve [Phase 3's concrete scope](roadmap.md#next-proposal-phase-3):
replaceable scheduling policies, safe continuation admission, fake-clock fairness
tests, and reproducible scheduler workloads/benchmarks. Later phases still require
their own approval.
