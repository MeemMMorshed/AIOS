# Runtime architecture

AIOS is a userspace Go runtime with explicit composition roots. The console,
gRPC control host, inference/tool demos and durable workers select the components
they need; they are not one automatically shared distributed runtime. See
[implementation status](../implementation-status.md) for delivery evidence and
[the final review](final-review.md) for guarantees and gaps. The architecture is
inspired by [Mei et al., AIOS](https://arxiv.org/html/2403.16971v5); this implementation
and its measurements are independent.

## Implemented ownership

| Component | State owned | Boundary |
|---|---|---|
| Runtime coordinator | Step progression, queues, bounded workers | Register, control, dispatch, wait, shutdown |
| Process Manager | In-memory ACBs, lifecycle versions/history | Only writer of in-memory process state |
| Scheduler | Ordering policy | FCFS, per-agent RR, priority aging, token eligibility; no provider I/O |
| Inference Manager | In-memory reservations, provider capacity, account usage | Bounded calls/retries and conservative unknown usage |
| Context Manager | Message groups and snapshots | Full/window/token/summary/retrieval strategies |
| Memory Store | Namespaced PostgreSQL records and grants | Authorized reads, expiry, revision checks, exact vector search |
| Tool Executor | Capabilities, quotas, approvals and operation records | Host-owned calculator/file/MCP calls; no arbitrary shell |
| Durable Store/Runtime | Run leases, operation journal, checkpoints, durable budgets | Fenced transitions, atomic completion, explicit reconciliation |
| Workflow extension | Outboxes, mailbox acknowledgements, child allocations | Transactional send/delegate, narrowed authority, bounded trees |
| Management adapter | HTTP authority, credentials, bounded request admission | Calls runtime methods; never mutates ACBs directly |
| Telemetry | Fixed metrics, bounded span ring/export queue | Observes events; never advances correctness state |

The in-memory inference ledger and the durable operation ledger are distinct
contracts. Hosts must connect trusted program operations to their external adapters;
loading a package does not automatically centralize every possible resource access.
Composition roots inject dependencies. APIs return copied records and narrow values,
not mutable shared maps. Durable checkpoint/budget/workflow changes use PostgreSQL
transactions; in-memory state uses mutexes and channel notifications.

```mermaid
flowchart TB
    PY[Python control SDK] --> RPC[aiosrpc: gRPC control host]
    RPC --> MEM[Bounded in-memory runtime]
    RPC --> PYPROGRAM[Trusted local Python step program]
    RPC --> INFER
    BROWSER[React console] --> WEB[aiosweb: HTTP management host]
    WEB --> OWN[Console in-memory runtime]
    WEB --> METRICS[Prometheus and optional OTLP]
    METRICS --> GRAFANA[Grafana]
    HOST[Trusted Go program hosts] --> INFER[Inference and provider adapters]
    HOST --> TOOLS[Authorized tool executor and MCP]
    HOST --> CONTEXT[Context strategies and memory grants]
    CONTEXT --> DB[(PostgreSQL)]
    WORKER[aioscollab / aiosrecover] --> DURABLE[Durable runtime and workflow journal]
    DURABLE --> DB
```

Each in-memory composition root has its own state. `aiosweb --rpc-address` can
explicitly share its runtime with a loopback gRPC listener. The default Compose
worker and dashboard remain separate. Durable programs and private memory can use
PostgreSQL, but the console never exposes arbitrary checkpoints or private records.

## Language and execution boundaries

Go owns execution, resource access, lifecycle and persistence. Python provides a
typed control SDK: register server-owned kinds, control them, wait and inspect
history. An opt-in local subprocess protocol now executes a host-selected Python
program and supports one host-managed inference or calculator action per step. Go
controls provider/model, tool grants, identities and allowances, then returns the
result to that Python step. A separate recovery host checkpoints deterministic Python
state transformations in PostgreSQL. See [Python execution](../python-execution.md).
Remote worker transport and durable external Python actions remain future work.
No agent gains authority simply by naming another agent or run ID.

One cooperative step is active per in-memory run. Returning a Waiting transition
releases its executor; a synchronous provider call inside a step occupies the worker
until it returns. Provider/tool capacity is independently bounded. Coordinator locks
are not held across agent code or external I/O. Cancellation cannot forcibly interrupt
an uncooperative Go function. Durable workers additionally fence ownership with leases;
lease expiry cannot prove that an external effect did not happen.

## Detailed contracts

- [In-memory runtime](core-runtime.md)
- [Agent execution, ACB, and lifecycle](execution.md)
- [Scheduling and concurrency](scheduling.md)
- [Inference, context, and memory](resources.md)
- [Security and tools](security.md)
- [Persistence and recovery](recovery.md)
- [Messaging and delegation](messaging.md)
- [Benchmark methodology](benchmarks.md)
- [Local deployment](../../deployments/README.md)
- [Decision records](../adr/README.md)

Protocol Buffers version the external control interface. Go packages call each other
directly. The current evidence does not justify Redis, Kubernetes or splitting the
runtime into independent network services.
