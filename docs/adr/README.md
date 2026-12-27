# Architecture Decision Records

These records capture the approved direction. "Accepted" describes a design
decision; it does not mean the feature is implemented. Track delivery separately
in [implementation status](../implementation-status.md). Amend decisions with a
superseding record when evidence changes the design.

| Record | Decision |
|---|---|
| [0001](0001-go-runtime.md) | Go for runtime coordination |
| [0002](0002-python-agents.md) | Python for explicit agent steps and evaluations |
| [0003](0003-modular-runtime.md) | One modular application |
| [0004](0004-cooperative-boundaries.md) | Cooperative execution boundaries |
| [0005](0005-scheduling-policies.md) | Separate scheduling engine from policy |
| [0006](0006-grpc-and-http.md) | gRPC for workers; HTTP for management when needed |
| [0007](0007-postgresql.md) | PostgreSQL durability after in-memory correctness |
| [0008](0008-memory-isolation.md) | Explicit namespaces and grants |
| [0009](0009-tool-security.md) | Runtime-enforced tool authorization |
| [0010](0010-recovery-guarantees.md) | Journal and reconcile uncertain external effects |
| [0011](0011-model-routing.md) | Deterministic, capability-aware model routing |
| [0012](0012-local-console-and-observability.md) | Local console and bounded observability |
| [0013](0013-local-container-delivery.md) | Local containers and explicit persistence boundaries |
