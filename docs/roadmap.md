# Roadmap

Each phase requires an explicit proposal and user approval before implementation.
Approval for Phase 1 does not authorize subsequent phases. Keep tests passing between
phases; do not commit, push, publish, or provision paid infrastructure automatically.

| Phase | Scope | Exit evidence | Status |
|---|---|---|---|
| 1 | Architecture, Go bootstrap/config, Python packaging, tooling and CI | Build, config/CLI tests, package checks, docs | Approved; implementation tracked in status document |
| 2 | ACB, lifecycle, Process Manager, mock steps, bounded workers | Transition table, concurrent cancellation, race tests | Awaiting approval |
| 3 | FCFS, RR, priority/aging, token-aware, backpressure | Policy tests and first reproducible scheduler benchmark | Planned |
| 4 | Central inference and provider adapters | Reservations, limits, retries, provider failure tests | Planned |
| 5 | gRPC SDK and three demos; basic authorized read-only tools | Go/Python integration and controlled end-to-end tasks | Planned |
| 6 | Context strategies and durable private memory | Context invariants, PostgreSQL and isolation tests | Planned |
| 7 | MCP, quotas, approvals, audit | Authorization and adversarial integration tests | Planned |
| 8 | Journal, checkpoints, leases, recovery | Crash injection and uncertain-effect handling | Planned |
| 9 | Messaging and bounded delegation | Duplicate delivery, budgets, collaborative demo | Planned |
| 10 | Full evaluation and measured optimization | Versioned datasets, raw results, experiment report | Planned |
| 11 | OpenTelemetry, Prometheus, Grafana, React dashboard | Runtime-backed management and observability | Planned |
| 12 | Compose, image CI, final review; optional Kubernetes | Reproducible deployment and final guarantees review | Planned |

## MVP gate after Phase 5

Demonstrate concurrent Go-managed agents, valid lifecycle transitions, FCFS/RR/priority,
central model access, typed Python submission, three small demos, configurable budgets,
cancellation, race-tested execution, early metrics/history, and reproducible scheduler
benchmarks. Basic authorization precedes external tool access. Token-aware scheduling
is included in Phase 3 work but not necessary for the first working vertical slice.

The MVP uses in-memory state and does not claim crash recovery. More advanced context,
MCP, semantic memory, delegation, dashboards, and deployment follow the stable core.
No transformer implementation, KV-cache manipulation, GPU scheduling, Redis, or
microservices are introduced solely to expand the technology list.

## Next proposal: Phase 2

Objective: establish correct in-memory lifecycle and bounded mock execution before
adding policies or providers. Proposed files: `internal/process/` ACB/state/manager
and table-driven tests; `internal/runtime/` mock step executor, coordinator, shutdown
and concurrency tests; extend `cmd/aiosd` only with an explicitly named mock demo.
Update architecture, status, and learning notes with the implementation.

Use copied state snapshots and short mutex sections. Use channels for bounded work
handoff, not a goroutine per queued request. Alternatives include a single event-loop
owner for all state or per-agent goroutines; start with the simpler ownership model
and measure contention before changing it. Do not introduce provider or Python RPC
dependencies in this phase.

Acceptance: every valid/invalid transition tested; bounded active workers and queue;
pause/resume at safe boundaries; cancel/complete race handled; safe new attempt for
restart; monotonic history; graceful shutdown; Go race tests pass. Document process
termination limits and absence of persistence. Approval is still required.
