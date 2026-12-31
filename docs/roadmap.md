# Roadmap

Each phase requires an explicit proposal and user approval before implementation.
Approval for one phase does not authorize subsequent phases. Keep tests passing between
phases; do not commit, push, publish, or provision paid infrastructure automatically.

| Phase | Scope | Exit evidence | Status |
|---|---|---|---|
| 1 | Architecture, Go bootstrap/config, Python packaging, tooling and CI | Build, config/CLI tests, package checks, docs | Complete |
| 2 | ACB, lifecycle, Process Manager, mock steps, bounded workers | Transition table, concurrent cancellation, race tests | Approved and implemented; see status document |
| 3 | FCFS, RR, priority/aging, token-aware, backpressure | Policy tests and first reproducible scheduler benchmark | Approved and implemented |
| 4 | Central inference and provider adapters | Reservations, limits, retries, provider failure tests | Complete for bounded non-streaming text calls; see learning notes |
| 5 | gRPC control SDK and three demos; authorized runtime reads | Go/Python integration and controlled end-to-end tasks | Implemented; local operator control scope |
| 6 | Context strategies and durable private memory | Context invariants, PostgreSQL and isolation tests | Approved and implemented |
| 7 | MCP, quotas, approvals, audit | Authorization and adversarial integration tests | Implemented for trusted host tool execution and bounded MCP HTTP; see learning notes |
| 8 | Journal, checkpoints, leases, recovery | Crash injection and uncertain-effect handling | Implemented for opt-in versioned durable programs; see recovery guide |
| 9 | Messaging and bounded delegation | Duplicate delivery, budgets, collaborative demo | Implemented for durable Go programs; see collaboration guide |
| 10 | Full evaluation and measured optimization | Versioned datasets, raw results, experiment report | Implemented for local synthetic workloads; production studies remain separate |
| 11 | OpenTelemetry, Prometheus, Grafana, React dashboard | Runtime-backed management and observability | Implemented for a local operator console and opt-in telemetry; see observability guide |
| 12 | Compose, image CI, final review; optional Kubernetes | Reproducible deployment and final guarantees review | Implemented for local Compose; optional Kubernetes deferred |

## MVP gate after Phase 5

Phase 5 delivered the approved control API and mock demos. Subsequent increments
added trusted local Python step execution, managed inference/calculator actions through
the RPC host and durable pure Python state through the recovery host. A general remote
worker protocol and durable external Python actions remain future work. See [Phase 5 delivery](learning/phase-5.md) and
[current Python execution](python-execution.md). The broader MVP gate needs a fresh
end-to-end review before being declared complete.

Demonstrate concurrent Go-managed agents, valid lifecycle transitions, FCFS/RR/priority,
central model access, typed Python submission, three small demos, configurable budgets,
cancellation, race-tested execution, early metrics/history, and reproducible scheduler
benchmarks. Basic authorization precedes external tool access. Token-aware scheduling
is included in Phase 3 work but not necessary for the first working vertical slice.

The MVP uses in-memory state and does not claim crash recovery. More advanced context,
MCP, semantic memory, delegation, dashboards, and deployment follow the stable core.
No transformer implementation, KV-cache manipulation, GPU scheduling, Redis, or
microservices are introduced solely to expand the technology list.

## Approved and implemented: Phase 7

The user approved the next milestone. Added a shared tool executor, immutable
registry, host-managed grants, exact-operation approvals, quotas, bounded audit
history, calculator and root-confined file reads. Runtime ToolStep releases workers
while approval is pending. MCP HTTP sessions support bounded JSON/SSE responses,
reviewed discovery and pinned schemas. CI runs the real loopback MCP fixture and
approval demo. See [delivery, verification and limits](learning/phase-7.md).
Durable execution was added in the subsequent milestone.

## Approved and implemented: Phase 8

The user approved continuation and requested multiple focused commits without phase
numbers in commit messages. Added PostgreSQL execution records, versioned snapshots,
operation intents and outcomes, durable allowances, safe-boundary checkpoints,
leases and fencing, a bounded durable worker pool, and explicit reconciliation.
Process-crash tests cover six dispatch/commit boundaries. The `aiosrecover` counter
demonstrates execution across independent processes. See [scope and verification](learning/phase-8.md).
Existing in-memory steppers and the mock-control RPC retain their original behavior.
Messaging and delegation were added in the subsequent milestone.

## Approved and implemented: Phase 9

The user approved continuation. Added transactional message outboxes and acknowledgements,
bounded mailboxes, explicit routes, expiry, capability-limited child creation,
conserved workflow budgets, descendant cancellation and durable child notifications.
The collaborative demo computes a sum of squares with child agents and an asynchronous
parent. Single-worker and process-crash tests verify progress without blocking a worker
on a child. See [collaboration delivery](learning/phase-9.md). Evaluation followed in
the subsequently approved milestone.

## Approved and implemented: Phase 10

The user approved continuation with multiple focused commits and no phase numbers
in commit messages. Added versioned synthetic task/fact/model fixtures, actual-worker
and direct-baseline evaluations, independent worker/provider capacity sweeps, context
retention and fictional offline routing experiments. The collector preserves raw
observations, environment and command metadata, security/race-test events and crash
outcomes. The generated report records scope and limitations. Measurements justified
an FCFS first-eligible fast path with unchanged virtual schedule output. See
[evaluation delivery](learning/phase-10.md). Observability followed in the next
approved milestone.

## Approved and implemented: Phase 11

The user approved continuation and retained the preference for multiple focused
commits without phase numbers. Added bounded metrics/spans, optional OTLP export,
payload-free logs, durable checkpoint/recovery observations, and a loopback operator
HTTP service. The React/TypeScript console supports real lifecycle controls,
priority/policy changes, exact-operation approvals, history/spans, runtime metrics
and recorded benchmark comparisons. Prometheus/Grafana files were validated locally;
Chromium covers desktop/mobile workflows. See [delivery and limits](learning/phase-11.md).
Deployment and final review were subsequently approved and implemented; see the [delivery guide](learning/phase-12.md).

## Approved and implemented: Phase 2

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
termination limits and absence of persistence. The user approved Phase 2 on
2026-12-15. The implementation uses a removable bounded queue and channels for
notifications so queued cancellation immediately frees capacity. See the
[implemented runtime guide](architecture/core-runtime.md).

## Approved and implemented: Phase 3

Objective: make execution opportunities fair and policy-controlled while preserving
Phase 2 lifecycle, cancellation, capacity, and shutdown guarantees.

Proposed files: `internal/scheduler/` engine/policy interfaces, FCFS, per-agent round
robin, priority with aging, token-aware eligibility, fake-clock tests, and Go benchmarks;
update `internal/runtime/` to dispatch one cooperative step per opportunity; add
`benchmarks/` workload definitions and a reproducible runner; extend configuration/CLI
with implemented policy selection and update architecture, ADRs, status, and learning notes.

Keep provider/GPU execution out of scope. Token demands are explicitly simulated
until real inference accounting arrives in Phase 4. Use a common engine for worker
bounds, cancellation, backpressure, and shutdown. Decide continuation-slot accounting
explicitly so a full queue cannot deadlock workers attempting to requeue themselves.

Trade-offs: FCFS is simple; per-agent RR offers opportunities rather than equal
wall-clock service; priority requires aging; token-aware selection depends on estimate
quality. FCFS/RR may coincide for one-pending-operation agents. Test bounded backlog
workloads as well as this common case without inventing differences.

Acceptance: deterministic ordering and aging tests, no lost/duplicate work under
cancellation and queue pressure, bounded workers/queues across requeue, Go race tests,
and recorded benchmark commands/configurations/raw observations for identical seeded
workloads. No assumption that one policy wins. The user approved Phase 3.

## Approved and implemented: Phase 4

Build `internal/inference/` with provider interfaces, fake-provider tests, atomic
token/cost reservations, concurrency/rate limits, timeouts, classified errors, and
bounded retries. Add OpenAI-compatible and Ollama adapters after the accounting
contract works. Update configuration, CLI, ADRs and learning notes. Deterministic
tests must cover overspending races, uncertain usage, cancellation and capacity
release. Real provider tests remain opt-in and financially bounded. Provider
requests consume centrally managed allowances; simulated scheduler demands remain
distinct from measured provider usage. The user approved Phase 4. See
[delivery and remaining scope](learning/phase-4.md).

## Approved and implemented: Phase 12

Digest-pinned images, local Compose profiles, bounded mounted credentials, explicit
container networking, image/deployment CI, backup/restore validation and final
architecture review. See [deployment](../deployments/README.md) and the
[guarantees review](architecture/final-review.md). This closes the local delivery
milestone; subsequent Python execution increments are documented separately. Kubernetes and public deployment
remain separate choices. Further functional scope requires a concrete proposal.
