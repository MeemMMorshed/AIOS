# Scheduling and concurrency

Status: Phase 3 implements all four policies and step-boundary dispatch. The runtime
owns queue mutation and synchronization; `scheduler.Policy.Select` is the compiled
selection interface. The fuller interface below is a design direction, not an
additional implemented API. See [current behavior](../learning/phase-3.md).

## Engine and policy

The engine owns synchronization, bounded admission, cancellation, resource checks,
dispatch, and shutdown. A policy implements Enqueue(work), Remove(id),
Select(now, capacity), OnCompletion(outcome), and Snapshot(). These signatures are
conceptual; define small Go interfaces with the first real implementation.

Each work item carries agent/run/operation IDs, operation kind, arrival sequence,
base priority, ready timestamp, estimated tokens, deadline, and cancellation identity.
Policies do no network I/O. Inject a clock to make aging and eligibility deterministic.
Resource reservation must succeed before dispatch; failed admission must leave the
work queued or return an explicit error, never silently lose it.

| Policy | Rule | Limitation |
|---|---|---|
| FCFS | Oldest eligible request; stable enqueue sequence | Older backlogs can dominate |
| Round robin | Per-agent FIFO queues, rotate after one operation | Equal opportunities are not equal service time |
| Priority | Highest aged priority, FIFO ties | Fairness requires aging and finite service |
| Token-aware | Prefer fitting estimated token demands, with aging | Estimate errors and large-request starvation |

Aging must eventually promote continuously eligible work under finite durations
and bounded admission. Budget-exhausted or provider-blocked work is not eligible.
Document whether blocked heads can be bypassed: FCFS here orders *eligible* work,
not every request regardless of its resource availability.

With one outstanding request per agent, FCFS and round robin may coincide. Report
that honestly. Synthetic queue tests can include bounded backlogs; any agent batching
used in integration benchmarks must also be implemented in the execution contract.

## Boundaries and workflow

One Python step or complete inference/tool operation is a scheduling quantum.
Streaming tokens are not preemption points. Scheduling does not control GPU kernels.
Use separate bounded capacity for agent steps, provider calls, and tools so a slow
provider does not consume every agent-step worker.

```mermaid
flowchart TD
    IN[Validated work] --> ROOM{Queue has capacity?}
    ROOM -- No --> REJECT[Explicit overload error]
    ROOM -- Yes --> Q[Enqueue with stable sequence]
    Q --> ELIG{Not cancelled and resources available?}
    ELIG -- No --> WAIT[Retain or remove with reason]
    WAIT --> Q
    ELIG -- Yes --> PICK[Policy selects work]
    PICK --> RESERVE[Acquire execution permit]
    RESERVE --> RUN[Bounded executor]
    RUN --> RESULT[Publish correlated result]
    RESULT --> RELEASE[Release permit exactly once]
    RELEASE --> ADVANCE[Coordinator advances or terminates run]
```

Queue full is visible backpressure, not a new goroutine waiting indefinitely.
Cancellation removes queued work, signals active work, and fences late completion.
No locks span provider calls. Select loops must observe shutdown and avoid leaked
senders. Slow telemetry subscribers have bounded buffers and cannot block execution.

Graceful shutdown stops admission, stops new dispatch, drains active operations
within a deadline, cancels remaining work, records outcomes, and waits for owned
goroutines. The in-memory runtime cannot recover from abrupt termination; the separate durable runtime uses PostgreSQL checkpoints and leases.

Tests: policy ordering, aging with a fake clock, queue bounds, cancelled selection,
permit release on every exit, concurrent producers, worker limits, and shutdown.
Use the Go race detector, then benchmark queue selection and complete workloads.
