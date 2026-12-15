# Runtime architecture

Status: the Process Manager and bounded mock runtime are implemented in Phase 2;
see [the current execution guide](core-runtime.md). Other manager interfaces below
remain design contracts. Introduce each interface with its first consumer rather than creating
empty packages. This userspace design is inspired by
[Mei et al., AIOS](https://arxiv.org/html/2403.16971v5); all implementation is independent.

## Ownership

| Component | State owned | Proposed operations / boundary |
|---|---|---|
| Runtime coordinator | Step progression and correlation | Submit, advance, stop; composes managers |
| Process Manager | ACBs, lifecycle versions, execution history | Register, start, pause, resume, cancel, restart, get, list, history |
| Scheduler | Ready queues and ordering | Enqueue, remove, select, complete, snapshot; no provider I/O |
| LLM Resource Manager | Reservations, provider capacity, usage ledger | Submit, cancel, settle; only provider credential holder |
| Context Manager | Message groups and snapshots | Append, prepare, snapshot, restore |
| Memory Manager | Namespaced records and grants | Put, get, query, expire; semantic search later |
| Tool Manager | Registry and operation records | Register, discover, validate, invoke, query outcome |
| Security Manager | Principals, capabilities, policy versions | Authorize principal/action/resource; approve exact operation |
| Communication Manager | Bounded mailboxes and delivery records | Send, receive, acknowledge, delegate |
| Checkpoint Manager | Durable snapshots and execution ownership | Save, claim, renew, recover |
| Observability | Events, counters, trace propagation | Consume structured events; never advance execution |

The Process Manager is the only lifecycle writer. The inference ledger is the
authoritative source for budget reservations; the ACB shows a snapshot. Managers
return copied records and accept narrow values, not shared mutable maps. The
composition root injects dependencies. Cross-component consistency is orchestrated
explicitly, with durable transactions introduced in Phase 8.

```mermaid
flowchart TB
    CLI[Workload submitter] --> API[gRPC transport]
    PY[Python agent workers] <--> API
    API --> AUTH[Identity and authorization]
    subgraph GO[Single Go runtime]
        AUTH --> R[Coordinator]
        R <--> P[Process Manager]
        R --> S[Scheduler: bounded queues]
        S --> E[Bounded executors]
        E --> L[LLM Resource Manager]
        E --> T[Tool Manager]
        L --> C[Context Manager]
        R --> M[Memory Manager]
        R -.-> I[Communication Manager]
        R -.-> K[Checkpoint Manager]
        R --> O[Events and metrics]
        L --> O
        T --> O
    end
    L --> PROVIDER[Simulated / OpenAI-compatible / Ollama]
    T --> DATA[Controlled read-only data]
    T -.-> MCP[Approved MCP servers]
    M -.-> DB[(PostgreSQL)]
    K -.-> DB
    O -.-> MON[Prometheus / OpenTelemetry / Grafana]
    DASH[Dashboard: later] -.-> API
```

This diagram describes the target system, including unimplemented solid nodes;
the current runtime has no API, provider, or tool integrations. The future browser API will use REST/SSE rather
than requiring browser-native gRPC. API and internal manager calls both enforce
authorization. Neither metrics consumers nor the dashboard can mutate ACBs directly.

## Language boundary and execution model

Go owns concurrency, resource allocation, provider/tool access, lifecycle, storage,
and coordination. Python owns agent decision logic, typed SDK models, examples,
and evaluations. A Python step returns an action; it does not acquire privileged
resources directly. SDK methods will construct typed actions or call authorized
runtime APIs. They never convey authority simply by naming an agent ID.

One bounded step is active per run. Waiting for an operation releases the step
executor. Provider and tool capacity are independently limited. A coordinator
must not hold its coordination lock across agent code or external I/O. Phase 2 uses
short mutex-protected updates and channel notifications; the replaceable scheduling
engine comes in Phase 3. Revisit sharding only after measurement.

## Detailed contracts

- [Implemented Phase 2 runtime](core-runtime.md)
- [Agent execution, ACB, and lifecycle](execution.md)
- [Scheduling and concurrency](scheduling.md)
- [Inference, context, and memory](resources.md)
- [Security and tools](security.md)
- [Persistence and recovery](recovery.md)
- [Messaging and delegation](messaging.md)
- [Benchmark methodology](benchmarks.md)
- [Decision records](../adr/README.md)

Go/Python boundaries use versioned Protocol Buffers in Phase 5. gRPC is not used
between Go packages. No Redis or microservices are justified for a single runtime.
