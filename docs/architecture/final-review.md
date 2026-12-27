# Final architecture and guarantees review

Reviewed for the local deployment milestone on 2026-12-26. This review evaluates the
implemented boundaries, not every feature in the original target architecture.

| Area | Implemented guarantee | Evidence and practical limit |
|---|---|---|
| Execution | Bounded workers/queues; versioned lifecycle transitions; cooperative controls | Race/lifecycle tests. Blocking/uncooperative host code cannot be forcibly preempted. |
| Scheduling | Four policies with deterministic policy fixtures and priority aging | Saved simulations and synthetic runtime observations. No wall-clock fairness or universal throughput claim. |
| Inference | Atomic reservations, bounded provider concurrency/retries and retained uncertain charges | Accounting/adversarial tests. Real-provider quality/latency studies and streaming/preemption remain outside scope. |
| Context/private memory | Five strategies, explicit namespace/grant checks, PostgreSQL revisions/expiry | Retrieval/isolation tests. Context compression can lose facts; synthetic fixtures are not semantic quality evaluations. |
| Tools | Host-owned capabilities, exact operation approvals, quota checks and bounded MCP HTTP | Adversarial path/approval/transport tests. Trusted Go programs are not sandboxed arbitrary user code. |
| Durability | Versioned checkpoints, fenced leases, transactional journal/budgets and bounded recovery | Separate-process crash tests. Unknown external effects require reconciliation; no general exactly-once guarantee. |
| Collaboration | Atomic outbox/checkpoint actions, bounded delegation, narrowed child authority, reserved budgets | Workflow/crash tests. Delivery records cannot make arbitrary outside consumers exactly-once. |
| Python boundary | Typed authenticated gRPC operator control and demos | Cross-language integration tests. Python worker/action execution and inference submission are not implemented. |
| Console | Authenticated server-owned programs, exact browser authority, bounded requests, memory-only browser token | API and Chromium tests. Single operator; runtime state and approvals disappear on restart. |
| Observability | Bounded labels/ring/queues, operation correlation and optional HTTP export | Privacy/export tests and real Compose scrape/provisioning. Lossy telemetry is not the durable journal; parentage is not persisted across messages. |
| Deployment | Pinned build inputs, non-root scratch app, localhost ports, per-service file mounts, persistent DB volumes | Image content/rebuild checks and Compose smoke. Local plaintext credentials and one DB owner account are not a remote production identity system. |
| Recovery operations | Logical backup restoration verified in a separate database; state survives container recreation | Compose smoke compares restored rows. No automated failover/PITR or external-effect rollback. |

## Review findings addressed

The old architecture overview described integrations as entirely future work and
implied Python workers existed in the target diagram. It now shows the implemented
composition roots and control-only SDK. Runtime waiting versus synchronous provider
occupancy is explicit. The in-memory and durable ledgers are described separately;
neither the dashboard nor a Docker volume is presented as a persistence upgrade.

Container networking initially conflicted with loopback-only listeners. An explicit
public loopback authority now permits container binding while preserving browser
checks. A separate hostname is accepted only for authenticated metrics. Secrets can
be read from bounded mounted files with ambiguous configuration rejected. These
changes have targeted adversarial tests and are exercised over real container ports.

Delivery documentation now specifies credential initialization versus rotation,
readiness versus workflow progress, backup restoration versus external reconciliation,
and compatible migrations versus blind binary rollback. CI tests assembled services
in addition to unit-level components. Base pins freeze inputs, so maintenance must
include deliberate dependency/image updates and rerunning validation; successful
Go/Python/npm audits do not constitute a whole-image or future security guarantee.

## Remaining product decisions

The most direct next functional scope is a constrained Python worker/action protocol
with host-managed inference/tool execution. Before implementation it needs a concrete
protocol, ownership/cancellation rules, bounded transport, failure handling, explicit
security boundaries and tests. It would address the original MVP gap. It is not
implicitly authorized by finishing deployment.

Public hosting needs identity/roles, TLS, managed secrets, a database privilege model,
capacity planning, operational monitoring and a threat model appropriate to its users.
Real models need financially bounded, representative quality/cost studies. Persisted
trace linkage, durable management UI and retention policies are separate choices.
Kubernetes remains optional; no measured deployment requirement currently needs it.

The project has no selected code license and no published package/image. Attribution
to the research paper does not license this repository. Registry publication and any
external deployment require a release decision and an identified target.
